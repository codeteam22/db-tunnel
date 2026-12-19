package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// ---------------------------------------------------------------- tampilan tanpa rahasia

type hostView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Group       string `json:"group"`
	Address     string `json:"address"`
	Port        int    `json:"port"`
	User        string `json:"user"`
	KeyID       string `json:"keyId"`
	IdentityID  string `json:"identityId"`
	JumpHostID  string `json:"jumpHostId"`
	Color       string `json:"color"`
	Notes       string `json:"notes"`
	HasPassword bool   `json:"hasPassword"`
	TunnelOnly  bool   `json:"tunnelOnly"`
}

type keyView struct {
	ID            string `json:"id"`
	Label         string `json:"label"`
	Type          string `json:"type"`
	Public        string `json:"public"`
	Fingerprint   string `json:"fingerprint"`
	CreatedAt     int64  `json:"createdAt"`
	HasPassphrase bool   `json:"hasPassphrase"`
}

type identityView struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	User        string `json:"user"`
	KeyID       string `json:"keyId"`
	HasPassword bool   `json:"hasPassword"`
}

func (a *App) stateView() map[string]any {
	out := map[string]any{}
	a.store.Read(func(d *Data) {
		hosts := make([]hostView, 0, len(d.Hosts))
		for _, h := range d.Hosts {
			hosts = append(hosts, hostView{h.ID, h.Name, h.Group, h.Address, h.Port, h.User, h.KeyID, h.IdentityID, h.JumpHostID, h.Color, h.Notes, h.Password != "", h.TunnelOnly})
		}
		keys := make([]keyView, 0, len(d.Keys))
		for _, k := range d.Keys {
			keys = append(keys, keyView{k.ID, k.Label, k.Type, k.Public, k.Fingerprint, k.CreatedAt, k.Passphrase != ""})
		}
		ids := make([]identityView, 0, len(d.Identities))
		for _, i := range d.Identities {
			ids = append(ids, identityView{i.ID, i.Label, i.User, i.KeyID, i.Password != ""})
		}
		out["hosts"], out["keys"], out["identities"] = hosts, keys, ids
		out["forwards"] = append([]Forward{}, d.Forwards...)
		out["snippets"] = append([]Snippet{}, d.Snippets...)
		out["known"] = append([]KnownHost{}, d.KnownHosts...)
		out["settings"] = d.Settings
	})
	home, _ := os.UserHomeDir()
	a.store.Read(func(d *Data) { out["hasPin"], out["lockMinutes"] = d.LockHash != "", d.LockMinutes })
	out["version"] = appVersion
	out["sessionLogDefault"] = a.sessionLogDir()
	out["dataPath"] = filepath.Join(configDir(), "data.json")
	out["home"] = home
	return out
}

func decodeJSON(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v)
}

func ok(w http.ResponseWriter, extra ...any) {
	m := map[string]any{"ok": true}
	for i := 0; i+1 < len(extra); i += 2 {
		m[extra[i].(string)] = extra[i+1]
	}
	writeJSON(w, 200, m)
}

func validPort(p int) bool { return p >= 1 && p <= 65535 }

// ---------------------------------------------------------------- rute

func (a *App) apiRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true, "state": a.stateView(), "status": a.forwardStatuses()})
	})

	// ---------------- host
	mux.HandleFunc("POST /api/hosts", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			hostView
			Password      string `json:"password"`
			ClearPassword bool   `json:"clearPassword"`
		}
		if err := decodeJSON(r, &in); err != nil {
			fail(w, 400, "data tidak valid")
			return
		}
		in.Name, in.Address, in.User, in.Group = strings.TrimSpace(in.Name), strings.TrimSpace(in.Address), strings.TrimSpace(in.User), strings.TrimSpace(in.Group)
		switch {
		case in.Name == "":
			fail(w, 422, "nama wajib diisi")
			return
		case in.Address == "":
			fail(w, 422, "alamat (IP / domain) wajib diisi")
			return
		case !validPort(in.Port):
			fail(w, 422, "port SSH tidak valid")
			return
		case in.JumpHostID != "" && in.JumpHostID == in.ID:
			fail(w, 422, "jump host tidak boleh dirinya sendiri")
			return
		}
		id := in.ID
		err := a.store.Update(func(d *Data) error {
			if in.KeyID != "" && d.key(in.KeyID) == nil {
				return errors.New("kunci tidak ditemukan")
			}
			if in.IdentityID != "" && d.identity(in.IdentityID) == nil {
				return errors.New("identitas tidak ditemukan")
			}
			if in.JumpHostID != "" && d.host(in.JumpHostID) == nil {
				return errors.New("jump host tidak ditemukan")
			}
			if in.User == "" && in.IdentityID == "" {
				return errors.New("isi user SSH atau pilih identitas")
			}
			var h *Host
			if id == "" {
				id = randomHex(8)
				d.Hosts = append(d.Hosts, Host{ID: id})
				h = &d.Hosts[len(d.Hosts)-1]
			} else if h = d.host(id); h == nil {
				return errors.New("host tidak ditemukan")
			}
			h.Name, h.Group, h.Address, h.Port, h.User = in.Name, in.Group, in.Address, in.Port, in.User
			h.KeyID, h.IdentityID, h.JumpHostID, h.Color, h.Notes = in.KeyID, in.IdentityID, in.JumpHostID, in.Color, in.Notes
			h.TunnelOnly = in.TunnelOnly
			if in.Password != "" {
				h.Password = in.Password
			} else if in.ClearPassword {
				h.Password = ""
			}
			return nil
		})
		if err != nil {
			fail(w, 422, err.Error())
			return
		}
		a.dropSftp(id)
		a.restartForwardsOf(id)
		ok(w, "id", id)
	})

	mux.HandleFunc("POST /api/hosts/{id}/duplicate", func(w http.ResponseWriter, r *http.Request) {
		var nid string
		err := a.store.Update(func(d *Data) error {
			h := d.host(r.PathValue("id"))
			if h == nil {
				return errors.New("host tidak ditemukan")
			}
			c := *h
			c.ID, c.Name = randomHex(8), h.Name+" (salinan)"
			nid = c.ID
			d.Hosts = append(d.Hosts, c)
			return nil
		})
		if err != nil {
			fail(w, 404, err.Error())
			return
		}
		ok(w, "id", nid)
	})

	mux.HandleFunc("DELETE /api/hosts/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		err := a.store.Update(func(d *Data) error {
			for _, f := range d.Forwards {
				if f.HostID == id {
					return fmt.Errorf("host masih dipakai port forward \"%s\" — hapus forward itu dulu", f.Label)
				}
			}
			for _, h := range d.Hosts {
				if h.JumpHostID == id {
					return fmt.Errorf("host ini jadi jump host untuk \"%s\"", h.Name)
				}
			}
			var found bool
			d.Hosts, found = removeByID(d.Hosts, id, func(h Host) string { return h.ID })
			if !found {
				return errors.New("host tidak ditemukan")
			}
			return nil
		})
		if err != nil {
			fail(w, 409, err.Error())
			return
		}
		a.dropSftp(id)
		ok(w)
	})

	// ---------------- keychain
	addKey := func(label, pemData, pass string) (string, error) {
		typ, pub, fp, err := keyInfo(pemData, pass)
		if err != nil {
			return "", err
		}
		id := randomHex(8)
		err = a.store.Update(func(d *Data) error {
			for _, k := range d.Keys {
				if k.Fingerprint == fp {
					return fmt.Errorf("kunci ini sudah ada di Keychain (\"%s\")", k.Label)
				}
			}
			d.Keys = append(d.Keys, Key{ID: id, Label: label, Type: typ, Public: pub, Fingerprint: fp, CreatedAt: time.Now().Unix(), Private: pemData, Passphrase: pass})
			return nil
		})
		return id, err
	}

	mux.HandleFunc("POST /api/keys/generate", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Label, Kind string }
		if err := decodeJSON(r, &in); err != nil || strings.TrimSpace(in.Label) == "" {
			fail(w, 422, "nama kunci wajib diisi")
			return
		}
		pemData, err := generateKey(in.Kind, in.Label)
		if err != nil {
			fail(w, 422, err.Error())
			return
		}
		id, err := addKey(strings.TrimSpace(in.Label), pemData, "")
		if err != nil {
			fail(w, 422, err.Error())
			return
		}
		log.Printf("kunci baru dibuat: %s (%s)", in.Label, in.Kind)
		ok(w, "id", id)
	})

	mux.HandleFunc("POST /api/keys/import", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Label, Pem, Path, Passphrase string }
		if err := decodeJSON(r, &in); err != nil {
			fail(w, 400, "data tidak valid")
			return
		}
		if in.Path != "" {
			b, err := os.ReadFile(in.Path)
			if err != nil {
				fail(w, 422, "berkas tidak bisa dibaca: "+err.Error())
				return
			}
			in.Pem = string(b)
			if in.Label == "" {
				in.Label = filepath.Base(in.Path)
			}
		}
		if strings.TrimSpace(in.Label) == "" {
			in.Label = "Kunci impor"
		}
		id, err := addKey(strings.TrimSpace(in.Label), in.Pem, in.Passphrase)
		if err != nil {
			fail(w, 422, err.Error())
			return
		}
		ok(w, "id", id)
	})

	mux.HandleFunc("GET /api/keys/local-files", func(w http.ResponseWriter, r *http.Request) {
		ok(w, "files", localKeyFiles())
	})

	mux.HandleFunc("POST /api/keys/{id}/rename", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Label string }
		if err := decodeJSON(r, &in); err != nil || strings.TrimSpace(in.Label) == "" {
			fail(w, 422, "nama wajib diisi")
			return
		}
		err := a.store.Update(func(d *Data) error {
			k := d.key(r.PathValue("id"))
			if k == nil {
				return errors.New("kunci tidak ditemukan")
			}
			k.Label = strings.TrimSpace(in.Label)
			return nil
		})
		if err != nil {
			fail(w, 404, err.Error())
			return
		}
		ok(w)
	})

	mux.HandleFunc("DELETE /api/keys/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		err := a.store.Update(func(d *Data) error {
			for _, h := range d.Hosts {
				if h.KeyID == id {
					return fmt.Errorf("kunci dipakai host \"%s\"", h.Name)
				}
			}
			for _, i := range d.Identities {
				if i.KeyID == id {
					return fmt.Errorf("kunci dipakai identitas \"%s\"", i.Label)
				}
			}
			var found bool
			d.Keys, found = removeByID(d.Keys, id, func(k Key) string { return k.ID })
			if !found {
				return errors.New("kunci tidak ditemukan")
			}
			return nil
		})
		if err != nil {
			fail(w, 409, err.Error())
			return
		}
		ok(w)
	})

	mux.HandleFunc("GET /api/keys/export", func(w http.ResponseWriter, r *http.Request) {
		var k Key
		found := false
		a.store.Read(func(d *Data) {
			if p := d.key(r.URL.Query().Get("id")); p != nil {
				k, found = *p, true
			}
		})
		if !found {
			fail(w, 404, "kunci tidak ditemukan")
			return
		}
		name := regexp.MustCompile(`[^A-Za-z0-9._-]+`).ReplaceAllString(k.Label, "_")
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
		io.WriteString(w, k.Private)
		log.Printf("kunci privat diekspor: %s", k.Label)
	})

	mux.HandleFunc("POST /api/keys/{id}/install", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ HostID string }
		if err := decodeJSON(r, &in); err != nil {
			fail(w, 400, "data tidak valid")
			return
		}
		var k Key
		found := false
		a.store.Read(func(d *Data) {
			if p := d.key(r.PathValue("id")); p != nil {
				k, found = *p, true
			}
		})
		if !found {
			fail(w, 404, "kunci tidak ditemukan")
			return
		}
		cmd, err := installKeyCmd(k.Public, k.Label)
		if err != nil {
			fail(w, 422, err.Error())
			return
		}
		out, err := a.runOn(in.HostID, cmd)
		if err != nil {
			fail(w, 502, fmt.Sprintf("gagal: %v %s", err, strings.TrimSpace(out)))
			return
		}
		ok(w, "result", strings.TrimSpace(out))
	})

	// ---------------- identitas
	mux.HandleFunc("POST /api/identities", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			identityView
			Password string `json:"password"`
		}
		if err := decodeJSON(r, &in); err != nil {
			fail(w, 400, "data tidak valid")
			return
		}
		if strings.TrimSpace(in.Label) == "" || strings.TrimSpace(in.User) == "" {
			fail(w, 422, "nama & user wajib diisi")
			return
		}
		id := in.ID
		err := a.store.Update(func(d *Data) error {
			if in.KeyID != "" && d.key(in.KeyID) == nil {
				return errors.New("kunci tidak ditemukan")
			}
			var p *Identity
			if id == "" {
				id = randomHex(8)
				d.Identities = append(d.Identities, Identity{ID: id})
				p = &d.Identities[len(d.Identities)-1]
			} else if p = d.identity(id); p == nil {
				return errors.New("identitas tidak ditemukan")
			}
			p.Label, p.User, p.KeyID = strings.TrimSpace(in.Label), strings.TrimSpace(in.User), in.KeyID
			if in.Password != "" {
				p.Password = in.Password
			}
			return nil
		})
		if err != nil {
			fail(w, 422, err.Error())
			return
		}
		ok(w, "id", id)
	})

	mux.HandleFunc("DELETE /api/identities/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		err := a.store.Update(func(d *Data) error {
			for _, h := range d.Hosts {
				if h.IdentityID == id {
					return fmt.Errorf("identitas dipakai host \"%s\"", h.Name)
				}
			}
			d.Identities, _ = removeByID(d.Identities, id, func(i Identity) string { return i.ID })
			return nil
		})
		if err != nil {
			fail(w, 409, err.Error())
			return
		}
		ok(w)
	})

	// ---------------- port forward
	mux.HandleFunc("POST /api/forwards", func(w http.ResponseWriter, r *http.Request) {
		var in Forward
		if err := decodeJSON(r, &in); err != nil {
			fail(w, 400, "data tidak valid")
			return
		}
		in.Label, in.TargetHost, in.BindHost = strings.TrimSpace(in.Label), strings.TrimSpace(in.TargetHost), strings.TrimSpace(in.BindHost)
		if in.BindHost == "" {
			in.BindHost = "127.0.0.1"
		}
		if in.Type != "dynamic" && in.TargetHost == "" {
			in.TargetHost = "127.0.0.1"
		}
		switch {
		case in.Label == "":
			fail(w, 422, "nama wajib diisi")
			return
		case in.Type != "local" && in.Type != "remote" && in.Type != "dynamic":
			fail(w, 422, "jenis forward tidak dikenal")
			return
		case in.BindPort == appPort:
			fail(w, 422, "port itu dipakai aplikasi ini")
			return
		case in.Type != "dynamic" && !validPort(in.TargetPort):
			fail(w, 422, "port tujuan tidak valid")
			return
		}
		wasRunning := in.ID != "" && a.forwardRunning(in.ID)
		id := in.ID
		err := a.store.Update(func(d *Data) error {
			if d.host(in.HostID) == nil {
				return errors.New("pilih host SSH")
			}
			if in.BindPort == 0 {
				in.BindPort = 3307
				for _, o := range d.Forwards {
					if o.ID != id && o.Type != "remote" && o.BindPort >= in.BindPort {
						in.BindPort = o.BindPort + 1
					}
				}
			}
			if !validPort(in.BindPort) {
				return errors.New("port tidak valid")
			}
			for _, o := range d.Forwards {
				if o.ID != id && in.Type != "remote" && o.Type != "remote" && o.BindPort == in.BindPort {
					return fmt.Errorf("port lokal %d sudah dipakai forward \"%s\"", in.BindPort, o.Label)
				}
			}
			if id == "" {
				id = randomHex(8)
				in.ID = id
				d.Forwards = append(d.Forwards, in)
				return nil
			}
			p := d.forward(id)
			if p == nil {
				return errors.New("forward tidak ditemukan")
			}
			*p = in
			return nil
		})
		if err != nil {
			fail(w, 422, err.Error())
			return
		}
		if wasRunning {
			a.stopForward(id)
			if err := a.startForward(id); err != nil {
				fail(w, 409, "Tersimpan, tapi gagal diaktifkan lagi: "+err.Error())
				return
			}
		}
		ok(w, "id", id)
	})

	mux.HandleFunc("DELETE /api/forwards/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		a.stopForward(id)
		a.store.Update(func(d *Data) error {
			d.Forwards, _ = removeByID(d.Forwards, id, func(f Forward) string { return f.ID })
			return nil
		})
		a.rememberActive(id, false)
		ok(w)
	})
	mux.HandleFunc("POST /api/forwards/{id}/start", func(w http.ResponseWriter, r *http.Request) {
		if err := a.startForward(r.PathValue("id")); err != nil {
			fail(w, 409, err.Error())
			return
		}
		a.rememberActive(r.PathValue("id"), true)
		ok(w)
	})
	mux.HandleFunc("POST /api/forwards/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
		a.stopForward(r.PathValue("id"))
		a.rememberActive(r.PathValue("id"), false)
		ok(w)
	})
	mux.HandleFunc("GET /api/forwards/status", func(w http.ResponseWriter, r *http.Request) {
		ok(w, "status", a.forwardStatuses())
	})

	// ---------------- snippet
	mux.HandleFunc("POST /api/snippets", func(w http.ResponseWriter, r *http.Request) {
		var in Snippet
		if err := decodeJSON(r, &in); err != nil || strings.TrimSpace(in.Label) == "" || strings.TrimSpace(in.Command) == "" {
			fail(w, 422, "nama & perintah wajib diisi")
			return
		}
		id := in.ID
		err := a.store.Update(func(d *Data) error {
			if id == "" {
				id = randomHex(8)
				in.ID = id
				d.Snippets = append(d.Snippets, in)
				return nil
			}
			for i := range d.Snippets {
				if d.Snippets[i].ID == id {
					d.Snippets[i] = in
					return nil
				}
			}
			return errors.New("snippet tidak ditemukan")
		})
		if err != nil {
			fail(w, 422, err.Error())
			return
		}
		ok(w, "id", id)
	})
	mux.HandleFunc("DELETE /api/snippets/{id}", func(w http.ResponseWriter, r *http.Request) {
		a.store.Update(func(d *Data) error {
			d.Snippets, _ = removeByID(d.Snippets, r.PathValue("id"), func(s Snippet) string { return s.ID })
			return nil
		})
		ok(w)
	})

	// ---------------- known hosts, setelan, log, lain-lain
	mux.HandleFunc("DELETE /api/known", func(w http.ResponseWriter, r *http.Request) {
		addr := r.URL.Query().Get("addr")
		a.store.Update(func(d *Data) error {
			d.KnownHosts, _ = removeByID(d.KnownHosts, addr, func(k KnownHost) string { return k.Addr })
			return nil
		})
		log.Printf("known host dihapus: %s", addr)
		ok(w)
	})

	mux.HandleFunc("POST /api/settings", func(w http.ResponseWriter, r *http.Request) {
		var in Settings
		if err := decodeJSON(r, &in); err != nil {
			fail(w, 400, "data tidak valid")
			return
		}
		in.FontSize = max(9, min(in.FontSize, 32))
		in.Scrollback = max(500, min(in.Scrollback, 200000))
		in.KeepAlive = max(5, min(in.KeepAlive, 300))
		if strings.TrimSpace(in.FontFamily) == "" {
			in.FontFamily = defaultSettings().FontFamily
		}
		in.SessionLogDir = strings.TrimSpace(in.SessionLogDir)
		if in.SessionLogDir != "" && !filepath.IsAbs(in.SessionLogDir) {
			fail(w, 422, "folder rekaman harus jalur lengkap, mis. D:\\Log\\Sesi")
			return
		}
		var before bool
		a.store.Read(func(d *Data) { before = d.Settings.StartWithWindows })
		if in.StartWithWindows != before {
			if err := applyStartWithWindows(in.StartWithWindows); err != nil {
				fail(w, 500, "gagal mengatur mulai bersama Windows: "+err.Error())
				return
			}
		}
		a.store.Update(func(d *Data) error { d.Settings = in; return nil })
		ok(w)
	})

	mux.HandleFunc("GET /api/log", func(w http.ResponseWriter, r *http.Request) {
		b, _ := os.ReadFile(filepath.Join(configDir(), "log.txt"))
		lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
		if len(lines) > 400 {
			lines = lines[len(lines)-400:]
		}
		ok(w, "lines", lines)
	})

	mux.HandleFunc("POST /api/open", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ URL string }
		if err := decodeJSON(r, &in); err != nil || !(strings.HasPrefix(in.URL, "http://") || strings.HasPrefix(in.URL, "https://")) {
			fail(w, 422, "hanya tautan http/https")
			return
		}
		openBrowser(in.URL)
		ok(w)
	})

	mux.HandleFunc("POST /api/clientlog", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Msg string }
		decodeJSON(r, &in)
		if len(in.Msg) > 2000 {
			in.Msg = in.Msg[:2000]
		}
		log.Printf("[ui] %s", in.Msg)
		ok(w)
	})

	mux.HandleFunc("POST /api/quit", func(w http.ResponseWriter, r *http.Request) {
		ok(w)
		go func() {
			a.shutdown()
			log.Printf("%s ditutup dari tombol Keluar", windowTitle)
			time.Sleep(300 * time.Millisecond)
			os.Exit(0)
		}()
	})
}

// restartForwardsOf menyalakan ulang forward aktif yang memakai host yang baru diedit.
func (a *App) restartForwardsOf(hostID string) {
	var ids []string
	a.store.Read(func(d *Data) {
		for _, f := range d.Forwards {
			if f.HostID == hostID {
				ids = append(ids, f.ID)
			}
		}
	})
	for _, id := range ids {
		if a.forwardRunning(id) {
			a.stopForward(id)
			if err := a.startForward(id); err != nil {
				log.Printf("restart forward %s: %v", id, err)
			}
		}
	}
}
