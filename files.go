package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// FS = satu sisi panel SFTP: "local" (laptop) atau ID host (lewat SFTP).
type FS interface {
	Home() (string, error)
	Clean(p string) string
	Join(dir, name string) string
	Parent(p string) string
	Base(p string) string
	Sep() string
	List(p string) ([]FileEntry, error)
	Stat(p string) (os.FileInfo, error)
	Open(p string) (io.ReadCloser, error)
	Create(p string) (io.WriteCloser, error)
	Mkdir(p string) error
	Rename(from, to string) error
	Remove(p string, recursive bool) error
	Chmod(p string, mode os.FileMode) error
}

type FileEntry struct {
	Name  string `json:"name"`
	Dir   bool   `json:"dir"`
	Link  bool   `json:"link"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"`
	Mode  string `json:"mode"`
	Perm  string `json:"perm"`
}

func entryOf(fi os.FileInfo, dir, link bool) FileEntry {
	return FileEntry{Name: fi.Name(), Dir: dir, Link: link, Size: fi.Size(), Mtime: fi.ModTime().Unix(),
		Mode: fi.Mode().String(), Perm: fmt.Sprintf("%03o", fi.Mode().Perm())}
}

// ---------------------------------------------------------------- laptop

type localFS struct{}

func (localFS) Home() (string, error) { return os.UserHomeDir() }
func (localFS) Sep() string           { return `\` }
func (localFS) Clean(p string) string {
	if p == "" || p == "/" {
		return "/"
	}
	p = filepath.Clean(p)
	if len(p) == 2 && p[1] == ':' {
		p += `\`
	}
	return p
}
func (localFS) Join(dir, name string) string {
	if dir == "/" {
		return name
	}
	return filepath.Join(dir, name)
}
func (l localFS) Parent(p string) string {
	p = l.Clean(p)
	if p == "/" || filepath.Dir(p) == p {
		return "/" // "/" = daftar drive
	}
	return filepath.Dir(p)
}
func (localFS) Base(p string) string { return filepath.Base(p) }
func (l localFS) List(p string) ([]FileEntry, error) {
	if l.Clean(p) == "/" {
		var out []FileEntry
		for c := 'A'; c <= 'Z'; c++ {
			d := string(c) + `:\`
			if fi, err := os.Stat(d); err == nil {
				e := entryOf(fi, true, false)
				e.Name = d
				out = append(out, e)
			}
		}
		return out, nil
	}
	ents, err := os.ReadDir(p)
	if err != nil {
		return nil, err
	}
	out := make([]FileEntry, 0, len(ents))
	for _, e := range ents {
		fi, err := e.Info()
		if err != nil {
			continue
		}
		dir, link := fi.IsDir(), fi.Mode()&os.ModeSymlink != 0
		if link {
			if t, err := os.Stat(filepath.Join(p, e.Name())); err == nil {
				dir = t.IsDir()
			}
		}
		out = append(out, entryOf(fi, dir, link))
	}
	return out, nil
}
func (localFS) Stat(p string) (os.FileInfo, error)   { return os.Stat(p) }
func (localFS) Open(p string) (io.ReadCloser, error) { return os.Open(p) }
func (localFS) Create(p string) (io.WriteCloser, error) {
	return os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
}
func (localFS) Mkdir(p string) error                { return os.Mkdir(p, 0o755) }
func (localFS) Rename(from, to string) error        { return renameNoClobber(os.Stat, os.Rename, from, to) }
func (localFS) Chmod(p string, m os.FileMode) error { return os.Chmod(p, m) }
func (localFS) Remove(p string, recursive bool) error {
	if recursive {
		return os.RemoveAll(p)
	}
	return os.Remove(p)
}

// ---------------------------------------------------------------- server (SFTP)

type sftpFS struct{ c *sftp.Client }

func (s sftpFS) Home() (string, error) { return s.c.Getwd() }
func (sftpFS) Sep() string             { return "/" }
func (sftpFS) Clean(p string) string {
	if p == "" {
		return "/"
	}
	return path.Clean("/" + strings.TrimPrefix(p, "/"))
}
func (sftpFS) Join(dir, name string) string { return path.Join(dir, name) }
func (sftpFS) Parent(p string) string       { return path.Dir(p) }
func (sftpFS) Base(p string) string         { return path.Base(p) }
func (s sftpFS) List(p string) ([]FileEntry, error) {
	fis, err := s.c.ReadDir(p)
	if err != nil {
		return nil, err
	}
	out := make([]FileEntry, 0, len(fis))
	for _, fi := range fis {
		dir, link := fi.IsDir(), fi.Mode()&os.ModeSymlink != 0
		if link {
			if t, err := s.c.Stat(path.Join(p, fi.Name())); err == nil {
				dir = t.IsDir()
			}
		}
		out = append(out, entryOf(fi, dir, link))
	}
	return out, nil
}
func (s sftpFS) Stat(p string) (os.FileInfo, error)   { return s.c.Stat(p) }
func (s sftpFS) Open(p string) (io.ReadCloser, error) { return s.c.Open(p) }
func (s sftpFS) Create(p string) (io.WriteCloser, error) {
	return s.c.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
}
func (s sftpFS) Mkdir(p string) error { return s.c.Mkdir(p) }
func (s sftpFS) Rename(from, to string) error {
	return renameNoClobber(s.c.Stat, s.c.Rename, from, to)
}
func (s sftpFS) Chmod(p string, m os.FileMode) error { return s.c.Chmod(p, m) }
func (s sftpFS) Remove(p string, recursive bool) error {
	if recursive {
		return s.c.RemoveAll(p)
	}
	fi, err := s.c.Lstat(p)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		return s.c.RemoveDirectory(p)
	}
	return s.c.Remove(p)
}

func renameNoClobber(stat func(string) (os.FileInfo, error), rename func(string, string) error, from, to string) error {
	if _, err := stat(to); err == nil {
		return fmt.Errorf("\"%s\" sudah ada", to)
	}
	return rename(from, to)
}

// ---------------------------------------------------------------- pool SFTP

type sftpConn struct {
	ssh  *ssh.Client
	c    *sftp.Client
	last time.Time
}

func (a *App) fsFor(src string) (FS, error) {
	if src == "local" {
		return localFS{}, nil
	}
	a.sftpMu.Lock()
	defer a.sftpMu.Unlock()
	if sc := a.sftps[src]; sc != nil {
		if time.Since(sc.last) < 20*time.Second {
			sc.last = time.Now()
			return sftpFS{sc.c}, nil
		}
		if _, err := sc.c.Getwd(); err == nil { // masih hidup?
			sc.last = time.Now()
			return sftpFS{sc.c}, nil
		}
		sc.c.Close()
		sc.ssh.Close()
		delete(a.sftps, src)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	client, err := a.dialHost(ctx, src)
	if err != nil {
		msg, _ := humanErr(err)
		return nil, errors.New(msg)
	}
	c, err := sftp.NewClient(client, sftp.UseConcurrentWrites(true), sftp.UseConcurrentReads(true))
	if err != nil {
		client.Close()
		return nil, fmt.Errorf("SFTP tidak tersedia di host ini (%v) — akun khusus tunnel memang tidak bisa SFTP", err)
	}
	a.sftps[src] = &sftpConn{ssh: client, c: c, last: time.Now()}
	return sftpFS{c}, nil
}

func (a *App) dropSftp(hostID string) {
	a.sftpMu.Lock()
	defer a.sftpMu.Unlock()
	if sc := a.sftps[hostID]; sc != nil {
		sc.c.Close()
		sc.ssh.Close()
		delete(a.sftps, hostID)
	}
}

func (a *App) sftpJanitor() {
	for range time.Tick(time.Minute) {
		a.sftpMu.Lock()
		for id, sc := range a.sftps {
			if time.Since(sc.last) > 10*time.Minute {
				sc.c.Close()
				sc.ssh.Close()
				delete(a.sftps, id)
			}
		}
		a.sftpMu.Unlock()
	}
}

// ---------------------------------------------------------------- transfer

type Transfer struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	From     string `json:"from"`
	To       string `json:"to"`
	ToDir    string `json:"toDir"`
	Total    int64  `json:"total"`
	Files    int    `json:"files"`
	State    string `json:"state"` // running | done | error | canceled
	Error    string `json:"error"`
	Started  int64  `json:"started"`
	Finished int64  `json:"finished"`

	done   atomic.Int64
	cancel context.CancelFunc
}

type progressWriter struct {
	ctx context.Context
	w   io.Writer
	tr  *Transfer
}

func (p progressWriter) Write(b []byte) (int, error) {
	if err := p.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := p.w.Write(b)
	p.tr.done.Add(int64(n))
	return n, err
}

type progressReader struct {
	ctx context.Context
	r   io.Reader
	tr  *Transfer
}

func (p progressReader) Read(b []byte) (int, error) {
	if err := p.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := p.r.Read(b)
	p.tr.done.Add(int64(n))
	return n, err
}

type concurrentReaderFrom interface {
	ReadFromWithConcurrency(r io.Reader, concurrency int) (int64, error)
}

// copyStream memilih jalur tercepat: unggah ke SFTP = tulis paralel, unduh dari SFTP = baca paralel.
func copyStream(ctx context.Context, tr *Transfer, dst io.Writer, src io.Reader) error {
	if crf, ok := dst.(concurrentReaderFrom); ok {
		_, err := crf.ReadFromWithConcurrency(progressReader{ctx, src, tr}, 64)
		return err
	}
	_, err := io.Copy(progressWriter{ctx, dst, tr}, src)
	return err
}

func sizeOf(sfs FS, p string) (int64, int) {
	fi, err := sfs.Stat(p)
	if err != nil {
		return 0, 0
	}
	if !fi.IsDir() {
		return fi.Size(), 1
	}
	var total int64
	files := 0
	ents, _ := sfs.List(p)
	for _, e := range ents {
		if e.Link && e.Dir { // jangan ikuti symlink folder (bisa berputar)
			continue
		}
		s, f := sizeOf(sfs, sfs.Join(p, e.Name))
		total += s
		files += f
	}
	return total, files
}

func copyItem(ctx context.Context, tr *Transfer, sfs FS, sp string, dfs FS, dstDir string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	fi, err := sfs.Stat(sp)
	if err != nil {
		return err
	}
	dst := dfs.Join(dstDir, sfs.Base(sp))
	if fi.IsDir() {
		if _, err := dfs.Stat(dst); err != nil {
			if err := dfs.Mkdir(dst); err != nil {
				return fmt.Errorf("buat folder %s: %v", dst, err)
			}
		}
		ents, err := sfs.List(sp)
		if err != nil {
			return err
		}
		for _, e := range ents {
			if e.Link && e.Dir {
				continue
			}
			if err := copyItem(ctx, tr, sfs, sfs.Join(sp, e.Name), dfs, dst); err != nil {
				return err
			}
		}
		return nil
	}
	r, err := sfs.Open(sp)
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := dfs.Create(dst)
	if err != nil {
		return fmt.Errorf("tulis %s: %v", dst, err)
	}
	if err := copyStream(ctx, tr, w, r); err != nil {
		w.Close()
		return err
	}
	return w.Close()
}

func (a *App) startTransfer(from string, paths []string, to, toDir string) (*Transfer, error) {
	sfs, err := a.fsFor(from)
	if err != nil {
		return nil, err
	}
	dfs, err := a.fsFor(to)
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, errors.New("tidak ada yang dipilih")
	}
	for _, p := range paths {
		if from == to && sfs.Parent(p) == dfs.Clean(toDir) {
			return nil, errors.New("folder tujuan sama dengan folder asal")
		}
		if from == to && strings.HasPrefix(dfs.Clean(toDir)+"/", p+"/") {
			return nil, errors.New("tidak bisa menyalin folder ke dalam dirinya sendiri")
		}
	}
	label := sfs.Base(paths[0])
	if len(paths) > 1 {
		label = fmt.Sprintf("%s + %d lainnya", label, len(paths)-1)
	}
	ctx, cancel := context.WithCancel(context.Background())
	tr := &Transfer{ID: randomHex(6), Label: label, From: from, To: to, ToDir: toDir, State: "running", Started: time.Now().Unix(), cancel: cancel}
	a.trMu.Lock()
	a.transfers = append(a.transfers, tr)
	a.trMu.Unlock()
	go func() {
		var total int64
		files := 0
		for _, p := range paths {
			s, f := sizeOf(sfs, p)
			total += s
			files += f
		}
		a.trMu.Lock()
		tr.Total, tr.Files = total, files
		a.trMu.Unlock()
		var err error
		for _, p := range paths {
			if err = copyItem(ctx, tr, sfs, p, dfs, toDir); err != nil {
				break
			}
		}
		a.trMu.Lock()
		defer a.trMu.Unlock()
		tr.Finished = time.Now().Unix()
		switch {
		case ctx.Err() != nil:
			tr.State, tr.Error = "canceled", "dibatalkan"
		case err != nil:
			tr.State, tr.Error = "error", err.Error()
		default:
			tr.State = "done"
		}
		log.Printf("transfer %s %s→%s: %s %s", tr.Label, from, to, tr.State, tr.Error)
	}()
	return tr, nil
}

func (a *App) transferList() []map[string]any {
	a.trMu.Lock()
	defer a.trMu.Unlock()
	out := make([]map[string]any, 0, len(a.transfers))
	for _, t := range a.transfers {
		out = append(out, map[string]any{"id": t.ID, "label": t.Label, "from": t.From, "to": t.To, "toDir": t.ToDir,
			"total": t.Total, "done": t.done.Load(), "files": t.Files, "state": t.State, "error": t.Error,
			"started": t.Started, "finished": t.Finished})
	}
	return out
}

// ---------------------------------------------------------------- HTTP

// hapus rekursif hanya untuk folder yang cukup dalam (bukan /, /etc, /www, C:\, C:\Windows).
func safeToRemoveAll(fs FS, p string) bool {
	p = fs.Clean(p)
	if fs.Sep() == "/" {
		return strings.Count(strings.Trim(p, "/"), "/") >= 1
	}
	vol := filepath.VolumeName(p)
	rest := strings.Trim(strings.TrimPrefix(p, vol), `\`)
	return rest != "" && strings.Count(rest, `\`) >= 1
}

func (a *App) fileRoutes(mux *http.ServeMux) {
	type req struct {
		Src       string   `json:"src"`
		Path      string   `json:"path"`
		Paths     []string `json:"paths"`
		From      string   `json:"from"`
		To        string   `json:"to"`
		ToDir     string   `json:"toDir"`
		Mode      string   `json:"mode"`
		Content   string   `json:"content"`
		Recursive bool     `json:"recursive"`
	}
	decode := func(r *http.Request) (req, error) {
		var q req
		err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&q)
		return q, err
	}
	withFS := func(w http.ResponseWriter, src string) (FS, bool) {
		fs, err := a.fsFor(src)
		if err != nil {
			fail(w, 502, err.Error())
			return nil, false
		}
		return fs, true
	}

	mux.HandleFunc("GET /api/fs/ls", func(w http.ResponseWriter, r *http.Request) {
		src := r.URL.Query().Get("src")
		fs, ok := withFS(w, src)
		if !ok {
			return
		}
		p := r.URL.Query().Get("path")
		if p == "" {
			h, err := fs.Home()
			if err != nil {
				h = "/"
			}
			p = h
		}
		p = fs.Clean(p)
		ents, err := fs.List(p)
		if err != nil {
			if src != "local" {
				a.dropSftp(src)
			}
			fail(w, 400, fmt.Sprintf("Tidak bisa membuka %s: %v", p, err))
			return
		}
		sort.Slice(ents, func(i, j int) bool {
			if ents[i].Dir != ents[j].Dir {
				return ents[i].Dir
			}
			return strings.ToLower(ents[i].Name) < strings.ToLower(ents[j].Name)
		})
		writeJSON(w, 200, map[string]any{"ok": true, "path": p, "parent": fs.Parent(p), "sep": fs.Sep(), "entries": ents})
	})

	mux.HandleFunc("GET /api/fs/download", func(w http.ResponseWriter, r *http.Request) {
		fs, ok := withFS(w, r.URL.Query().Get("src"))
		if !ok {
			return
		}
		p := r.URL.Query().Get("path")
		fi, err := fs.Stat(p)
		if err != nil || fi.IsDir() {
			fail(w, 400, "hanya berkas yang bisa diunduh langsung")
			return
		}
		f, err := fs.Open(p)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": fs.Base(p)}))
		w.Header().Set("Content-Length", strconv.FormatInt(fi.Size(), 10))
		io.Copy(w, f)
	})

	mux.HandleFunc("POST /api/fs/upload", func(w http.ResponseWriter, r *http.Request) {
		fs, ok := withFS(w, r.URL.Query().Get("src"))
		if !ok {
			return
		}
		dir := r.URL.Query().Get("dir")
		mr, err := r.MultipartReader()
		if err != nil {
			fail(w, 400, "unggahan tidak valid")
			return
		}
		n := 0
		tr := &Transfer{}
		for {
			part, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				fail(w, 400, err.Error())
				return
			}
			if part.FileName() == "" {
				continue
			}
			dst := fs.Join(dir, filepath.Base(part.FileName()))
			f, err := fs.Create(dst)
			if err != nil {
				fail(w, 400, fmt.Sprintf("tulis %s: %v", dst, err))
				return
			}
			err = copyStream(r.Context(), tr, f, part)
			f.Close()
			if err != nil {
				fail(w, 400, fmt.Sprintf("unggah %s: %v", dst, err))
				return
			}
			n++
		}
		writeJSON(w, 200, map[string]any{"ok": true, "count": n})
	})

	mux.HandleFunc("POST /api/fs/mkdir", func(w http.ResponseWriter, r *http.Request) {
		q, err := decode(r)
		if err != nil {
			fail(w, 400, "data tidak valid")
			return
		}
		fs, ok := withFS(w, q.Src)
		if !ok {
			return
		}
		if err := fs.Mkdir(q.Path); err != nil {
			fail(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})

	mux.HandleFunc("POST /api/fs/rename", func(w http.ResponseWriter, r *http.Request) {
		q, err := decode(r)
		if err != nil {
			fail(w, 400, "data tidak valid")
			return
		}
		fs, ok := withFS(w, q.Src)
		if !ok {
			return
		}
		if err := fs.Rename(q.From, q.To); err != nil {
			fail(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})

	mux.HandleFunc("POST /api/fs/delete", func(w http.ResponseWriter, r *http.Request) {
		q, err := decode(r)
		if err != nil {
			fail(w, 400, "data tidak valid")
			return
		}
		fs, ok := withFS(w, q.Src)
		if !ok {
			return
		}
		for _, p := range q.Paths {
			if q.Recursive && !safeToRemoveAll(fs, p) {
				fail(w, 400, fmt.Sprintf("Menolak menghapus %s beserta isinya — folder terlalu dekat dengan akar sistem.", p))
				return
			}
			if err := fs.Remove(p, q.Recursive); err != nil {
				fail(w, 400, fmt.Sprintf("%s: %v", fs.Base(p), err))
				return
			}
			log.Printf("hapus %s:%s (rekursif=%v)", q.Src, p, q.Recursive)
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})

	mux.HandleFunc("POST /api/fs/chmod", func(w http.ResponseWriter, r *http.Request) {
		q, err := decode(r)
		if err != nil {
			fail(w, 400, "data tidak valid")
			return
		}
		m, err := strconv.ParseUint(q.Mode, 8, 32)
		if err != nil || m > 0o7777 {
			fail(w, 422, "mode tidak valid (contoh 644, 755)")
			return
		}
		fs, ok := withFS(w, q.Src)
		if !ok {
			return
		}
		if err := fs.Chmod(q.Path, os.FileMode(m)); err != nil {
			fail(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})

	mux.HandleFunc("GET /api/fs/read", func(w http.ResponseWriter, r *http.Request) {
		fs, ok := withFS(w, r.URL.Query().Get("src"))
		if !ok {
			return
		}
		p := r.URL.Query().Get("path")
		fi, err := fs.Stat(p)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		if fi.Size() > 2<<20 {
			fail(w, 413, "Berkas lebih dari 2 MB — unduh saja untuk dibuka.")
			return
		}
		f, err := fs.Open(p)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		defer f.Close()
		b, err := io.ReadAll(f)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		if bytes.IndexByte(b, 0) >= 0 {
			fail(w, 415, "Ini berkas biner — tidak bisa diedit sebagai teks.")
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "content": string(b), "size": fi.Size()})
	})

	mux.HandleFunc("POST /api/fs/write", func(w http.ResponseWriter, r *http.Request) {
		q, err := decode(r)
		if err != nil {
			fail(w, 400, "data tidak valid")
			return
		}
		fs, ok := withFS(w, q.Src)
		if !ok {
			return
		}
		f, err := fs.Create(q.Path) // O_TRUNC pada berkas yang ada → pemilik & izin tetap
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		if _, err := io.WriteString(f, q.Content); err != nil {
			f.Close()
			fail(w, 400, err.Error())
			return
		}
		if err := f.Close(); err != nil {
			fail(w, 400, err.Error())
			return
		}
		log.Printf("edit %s:%s (%d byte)", q.Src, q.Path, len(q.Content))
		writeJSON(w, 200, map[string]any{"ok": true})
	})

	mux.HandleFunc("POST /api/fs/copy", func(w http.ResponseWriter, r *http.Request) {
		q, err := decode(r)
		if err != nil {
			fail(w, 400, "data tidak valid")
			return
		}
		tr, err := a.startTransfer(q.From, q.Paths, q.To, q.ToDir)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "id": tr.ID})
	})

	mux.HandleFunc("GET /api/transfers", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true, "transfers": a.transferList()})
	})
	mux.HandleFunc("POST /api/transfers/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		a.trMu.Lock()
		for _, t := range a.transfers {
			if t.ID == r.PathValue("id") && t.cancel != nil {
				t.cancel()
			}
		}
		a.trMu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /api/transfers/clear", func(w http.ResponseWriter, r *http.Request) {
		a.trMu.Lock()
		keep := a.transfers[:0]
		for _, t := range a.transfers {
			if t.State == "running" {
				keep = append(keep, t)
			}
		}
		a.transfers = keep
		a.trMu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true})
	})
}

func (a *App) dropAllSftp() {
	a.sftpMu.Lock()
	defer a.sftpMu.Unlock()
	for id, sc := range a.sftps {
		sc.c.Close()
		sc.ssh.Close()
		delete(a.sftps, id)
	}
}
