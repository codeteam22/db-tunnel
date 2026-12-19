package main

import (
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jchv/go-webview2"
)

const (
	appName     = "DbTunnel"
	windowTitle = "DB Tunnel"
	appPort = 47800
	appSig  = "dbtunnel-ok"
)

//go:embed web/index.html web/app.css
var webFS embed.FS

type App struct {
	store   *Store
	token   string
	mu      sync.Mutex
	tunnels map[string]*Tunnel
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func openBrowser(url string) {
	exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

// Jendela Win32 + WebView2 wajib dijalankan di thread OS yang sama.
func init() { runtime.LockOSThread() }

func main() {
	baseURL := fmt.Sprintf("http://127.0.0.1:%d/", appPort)
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", appPort))
	if err != nil {
		// Sudah jalan? cukup buka lagi halamannya.
		cl := http.Client{Timeout: 2 * time.Second}
		if r, e := cl.Get(baseURL + "ping"); e == nil {
			b, _ := io.ReadAll(r.Body)
			r.Body.Close()
			if string(b) == appSig {
				if !focusWindow(windowTitle) {
					openBrowser(baseURL)
				}
				return
			}
		}
		showError(fmt.Sprintf("Port %d dipakai program lain, %s tidak bisa jalan.", appPort, appName))
		os.Exit(1)
	}

	if f, err := os.OpenFile(filepath.Join(configDir(), "log.txt"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
		log.SetOutput(f)
	}
	store, err := LoadStore()
	if err != nil {
		showError("Gagal membaca konfigurasi: " + err.Error())
		os.Exit(1)
	}
	app := &App{store: store, token: randomHex(16), tunnels: map[string]*Tunnel{}}
	for _, c := range store.List() {
		if c.AutoStart {
			if err := app.start(c.ID); err != nil {
				log.Printf("[%s] auto-start gagal: %v", c.Name, err)
			}
		}
	}

	log.Printf("%s jalan di %s", appName, baseURL)
	srv := &http.Server{Handler: app.routes(), ReadHeaderTimeout: 10 * time.Second}
	go func() { log.Fatal(srv.Serve(ln)) }()

	if os.Getenv("DBTUNNEL_HEADLESS") != "" { // untuk pengujian otomatis
		select {}
	}

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus: true,
		DataPath:  filepath.Join(configDir(), "webview"),
		WindowOptions: webview2.WindowOptions{
			Title:  windowTitle,
			Width:  1180,
			Height: 840,
			IconId: 1, // RT_GROUP_ICON #1 dari winres/winres.json
			Center: true,
		},
	})
	if w == nil { // WebView2 Runtime tidak ada → pakai browser
		log.Printf("WebView2 tidak tersedia, membuka browser")
		openBrowser(baseURL)
		select {}
	}
	w.Navigate(baseURL)
	w.Run() // berhenti saat jendela ditutup
	w.Destroy()
	app.stopAll()
	log.Printf("%s ditutup (jendela)", appName)
}

// ---------------------------------------------------------------- tunnel kontrol

func (a *App) start(id string) error {
	cfg, ok := a.store.Get(id)
	if !ok {
		return errors.New("server tidak ditemukan")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if t := a.tunnels[id]; t != nil {
		t.Stop()
	}
	t, err := StartTunnel(cfg, a.store)
	if err != nil {
		delete(a.tunnels, id)
		return err
	}
	a.tunnels[id] = t
	return nil
}

func (a *App) stop(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if t := a.tunnels[id]; t != nil {
		t.Stop()
		delete(a.tunnels, id)
	}
}

func (a *App) stopAll() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for id, t := range a.tunnels {
		t.Stop()
		delete(a.tunnels, id)
	}
}

func (a *App) running(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	t := a.tunnels[id]
	return t != nil && !t.stopped.Load()
}

type serverView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	SSHHost     string `json:"sshHost"`
	SSHPort     int    `json:"sshPort"`
	SSHUser     string `json:"sshUser"`
	KeyPath     string `json:"keyPath"`
	RemoteHost  string `json:"remoteHost"`
	RemotePort  int    `json:"remotePort"`
	DbUser      string `json:"dbUser"`
	LocalPort   int    `json:"localPort"`
	HostKey     string `json:"hostKey"`
	AutoStart   bool   `json:"autoStart"`
	HasPassword bool   `json:"hasPassword"`
	HasKeyPass  bool   `json:"hasKeyPass"`
	TunnelStatus
}

func (a *App) views() []serverView {
	list := a.store.List()
	out := make([]serverView, 0, len(list))
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, c := range list {
		v := serverView{
			ID: c.ID, Name: c.Name, SSHHost: c.SSHHost, SSHPort: c.SSHPort, SSHUser: c.SSHUser,
			KeyPath: c.KeyPath, RemoteHost: c.RemoteHost, RemotePort: c.RemotePort, DbUser: c.DbUser, LocalPort: c.LocalPort,
			HostKey: c.HostKey, AutoStart: c.AutoStart, HasPassword: c.Password != "", HasKeyPass: c.KeyPass != "",
			TunnelStatus: TunnelStatus{State: "off"},
		}
		if t := a.tunnels[c.ID]; t != nil {
			v.TunnelStatus = t.Status()
		}
		out = append(out, v)
	}
	return out
}

// ---------------------------------------------------------------- HTTP

type serverInput struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	SSHHost       string `json:"sshHost"`
	SSHPort       int    `json:"sshPort"`
	SSHUser       string `json:"sshUser"`
	Password      string `json:"password"`
	ClearPassword bool   `json:"clearPassword"`
	KeyPath       string `json:"keyPath"`
	KeyPass       string `json:"keyPass"`
	RemoteHost    string `json:"remoteHost"`
	RemotePort    int    `json:"remotePort"`
	DbUser        string `json:"dbUser"`
	LocalPort     int    `json:"localPort"`
	AutoStart     bool   `json:"autoStart"`
	ResetHostKey  bool   `json:"resetHostKey"`
}

func (in serverInput) validate() error {
	switch {
	case strings.TrimSpace(in.Name) == "":
		return errors.New("nama wajib diisi")
	case strings.TrimSpace(in.SSHHost) == "":
		return errors.New("host SSH wajib diisi")
	case strings.TrimSpace(in.SSHUser) == "":
		return errors.New("user SSH wajib diisi")
	case in.SSHPort < 1 || in.SSHPort > 65535:
		return errors.New("port SSH tidak valid")
	case in.RemotePort < 1 || in.RemotePort > 65535:
		return errors.New("port database di server tidak valid")
	case in.LocalPort != 0 && (in.LocalPort < 1024 || in.LocalPort > 65535 || in.LocalPort == appPort):
		return errors.New("port lokal harus 1024–65535")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"ok": false, "error": msg})
}

// guard: hanya dari browser lokal ini (cegah DNS-rebinding & CSRF) + token per-jalan untuk API.
func (a *App) guard(next http.Handler) http.Handler {
	allowed := map[string]bool{
		fmt.Sprintf("127.0.0.1:%d", appPort): true,
		fmt.Sprintf("localhost:%d", appPort): true,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowed[r.Host] {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && !allowed[strings.TrimPrefix(o, "http://")] {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") &&
			subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Token")), []byte(a.token)) != 1 {
			fail(w, http.StatusUnauthorized, "token tidak sah — muat ulang halaman")
			return
		}
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	index, _ := webFS.ReadFile("web/index.html")
	page := strings.Replace(string(index), "{{TOKEN}}", a.token, 1)
	css, _ := webFS.ReadFile("web/app.css")

	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, page)
	})
	mux.HandleFunc("GET /app.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css")
		w.Write(css)
	})
	mux.HandleFunc("GET /ping", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, appSig) })

	mux.HandleFunc("GET /api/servers", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true, "servers": a.views()})
	})

	mux.HandleFunc("POST /api/servers", func(w http.ResponseWriter, r *http.Request) {
		var in serverInput
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil {
			fail(w, 400, "data tidak valid")
			return
		}
		in.Name, in.SSHHost, in.SSHUser = strings.TrimSpace(in.Name), strings.TrimSpace(in.SSHHost), strings.TrimSpace(in.SSHUser)
		in.KeyPath = strings.Trim(strings.TrimSpace(in.KeyPath), `"`)
		if in.RemoteHost = strings.TrimSpace(in.RemoteHost); in.RemoteHost == "" {
			in.RemoteHost = "127.0.0.1"
		}
		if err := in.validate(); err != nil {
			fail(w, 422, err.Error())
			return
		}
		in.DbUser = strings.TrimSpace(in.DbUser)
		var c ServerCfg
		wasRunning := false
		if in.ID != "" {
			old, ok := a.store.Get(in.ID)
			if !ok {
				fail(w, 404, "server tidak ditemukan")
				return
			}
			c = old
			wasRunning = a.running(in.ID)
			// host/port SSH berubah → sidik jari lama tidak berlaku lagi
			if old.SSHHost != in.SSHHost || old.SSHPort != in.SSHPort || in.ResetHostKey {
				c.HostKey = ""
			}
		}
		c.ID, c.Name, c.SSHHost, c.SSHPort, c.SSHUser = in.ID, in.Name, in.SSHHost, in.SSHPort, in.SSHUser
		c.KeyPath, c.RemoteHost, c.RemotePort, c.LocalPort, c.AutoStart = in.KeyPath, in.RemoteHost, in.RemotePort, in.LocalPort, in.AutoStart
		c.DbUser = in.DbUser
		if in.Password != "" {
			c.Password = in.Password
		} else if in.ClearPassword {
			c.Password = ""
		}
		if in.KeyPass != "" {
			c.KeyPass = in.KeyPass
		}
		if c.KeyPath == "" {
			c.KeyPass = ""
		}
		if in.ID != "" {
			a.stop(in.ID)
		}
		saved, err := a.store.Put(c)
		if err != nil {
			fail(w, 422, err.Error())
			return
		}
		if wasRunning {
			if err := a.start(saved.ID); err != nil {
				fail(w, 409, "Tersimpan, tapi gagal diaktifkan lagi: "+err.Error())
				return
			}
		}
		writeJSON(w, 200, map[string]any{"ok": true, "id": saved.ID})
	})

	mux.HandleFunc("DELETE /api/servers/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		a.stop(id)
		if err := a.store.Delete(id); err != nil {
			fail(w, 404, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})

	mux.HandleFunc("POST /api/servers/{id}/start", func(w http.ResponseWriter, r *http.Request) {
		if err := a.start(r.PathValue("id")); err != nil {
			fail(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})

	mux.HandleFunc("POST /api/servers/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
		a.stop(r.PathValue("id"))
		writeJSON(w, 200, map[string]any{"ok": true})
	})

	mux.HandleFunc("POST /api/quit", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true})
		go func() {
			a.stopAll()
			log.Printf("%s ditutup dari halaman", appName)
			time.Sleep(300 * time.Millisecond)
			os.Exit(0)
		}()
	})

	mux.HandleFunc("GET /api/info", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true, "config": filepath.Join(configDir(), "servers.json"), "port": strconv.Itoa(appPort)})
	})

	return a.guard(mux)
}
