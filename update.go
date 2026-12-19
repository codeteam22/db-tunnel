package main

// Pembaruan otomatis dari GitHub Releases: aset "DbTunnel.exe" pada rilis terbaru.
// Exe yang sedang jalan diganti nama (Windows mengizinkan), exe baru ditaruh di tempatnya,
// lalu aplikasi ditutup dan exe baru dijalankan. Forward yang aktif dinyalakan lagi (Active).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	appVersion = "2.1.1"
	releaseAPI = "https://api.github.com/repos/codeteam22/db-tunnel/releases/latest"
	assetName  = "DbTunnel.exe"
)

type releaseInfo struct {
	Latest string `json:"latest"`
	Newer  bool   `json:"newer"`
	Notes  string `json:"notes"`
	URL    string `json:"url"`
	Page   string `json:"page"`
	Size   int64  `json:"size"`
}

var (
	relMu    sync.Mutex
	relCache *releaseInfo
	relAt    time.Time
)

// verLess membandingkan versi "1.2.3" (awalan v diabaikan).
func verLess(a, b string) bool {
	pa := strings.Split(strings.TrimPrefix(a, "v"), ".")
	pb := strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := 0; i < max(len(pa), len(pb)); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x < y
		}
	}
	return false
}

func checkRelease(force bool) (*releaseInfo, error) {
	relMu.Lock()
	defer relMu.Unlock()
	if !force && relCache != nil && time.Since(relAt) < 30*time.Minute {
		return relCache, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", releaseAPI, nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "DbTunnel-updater")
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, errors.New("tidak bisa menghubungi GitHub")
	}
	defer r.Body.Close()
	if r.StatusCode == 404 {
		return &releaseInfo{Latest: appVersion}, nil // belum ada rilis
	}
	if r.StatusCode != 200 {
		return nil, fmt.Errorf("GitHub menjawab %d", r.StatusCode)
	}
	var rel struct {
		Tag    string `json:"tag_name"`
		Body   string `json:"body"`
		Page   string `json:"html_url"`
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
			Size int64  `json:"size"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&rel); err != nil {
		return nil, err
	}
	info := &releaseInfo{Latest: strings.TrimPrefix(rel.Tag, "v"), Notes: rel.Body, Page: rel.Page}
	for _, a := range rel.Assets {
		if strings.EqualFold(a.Name, assetName) {
			info.URL, info.Size = a.URL, a.Size
		}
	}
	info.Newer = info.URL != "" && verLess(appVersion, info.Latest)
	relCache, relAt = info, time.Now()
	return info, nil
}

func (a *App) applyUpdate() error {
	info, err := checkRelease(true)
	if err != nil {
		return err
	}
	if !info.Newer {
		return errors.New("sudah versi terbaru")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	dir := filepath.Dir(exe)
	tmp := filepath.Join(dir, "DbTunnel.update.tmp")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", info.URL, nil)
	req.Header.Set("User-Agent", "DbTunnel-updater")
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		return errors.New("unduhan gagal: " + err.Error())
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return fmt.Errorf("unduhan gagal (HTTP %d)", r.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 100<<20))
	if err != nil {
		return err
	}
	if int64(len(b)) != info.Size || !bytes.HasPrefix(b, []byte("MZ")) {
		return errors.New("berkas unduhan tidak utuh — dibatalkan")
	}
	if err := os.WriteFile(tmp, b, 0o755); err != nil {
		return fmt.Errorf("tidak bisa menulis ke %s (%v)", dir, err)
	}
	old := filepath.Join(dir, "DbTunnel.old.exe")
	os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, exe); err != nil {
		os.Rename(old, exe)
		return err
	}
	log.Printf("pembaruan %s → %s terpasang, memulai ulang", appVersion, info.Latest)
	go func() {
		time.Sleep(300 * time.Millisecond) // biar jawaban HTTP sampai dulu
		a.shutdown()
		if a.srv != nil {
			a.srv.Close() // lepas port 47800 supaya exe baru bisa memakainya
		}
		if err := exec.Command(exe, "--after-update").Start(); err != nil {
			log.Printf("gagal menjalankan exe baru: %v", err)
		}
		os.Exit(0)
	}()
	return nil
}

// cleanupOldExe menghapus sisa exe lama setelah pembaruan.
func cleanupOldExe() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	old := filepath.Join(filepath.Dir(exe), "DbTunnel.old.exe")
	for i := 0; i < 20; i++ {
		if err := os.Remove(old); err == nil || errors.Is(err, os.ErrNotExist) {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func (a *App) updateRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/update/check", func(w http.ResponseWriter, r *http.Request) {
		info, err := checkRelease(r.URL.Query().Get("force") == "1")
		if err != nil {
			fail(w, 502, err.Error())
			return
		}
		ok(w, "current", appVersion, "release", info)
	})
	mux.HandleFunc("POST /api/update/apply", func(w http.ResponseWriter, r *http.Request) {
		if err := a.applyUpdate(); err != nil {
			fail(w, 409, err.Error())
			return
		}
		ok(w)
	})
}
