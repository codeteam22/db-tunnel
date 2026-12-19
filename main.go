package main

import (
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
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
	appSig      = "dbtunnel-ok"
)

// appPort: 47800; DBTUNNEL_PORT hanya untuk pengujian berdampingan dengan aplikasi yang sedang jalan.
var appPort = func() int {
	if p, err := strconv.Atoi(os.Getenv("DBTUNNEL_PORT")); err == nil && p > 1024 && p < 65536 {
		return p
	}
	return 47800
}()

//go:embed web/index.html web/app.css web/js web/vendor
var webFS embed.FS

type App struct {
	store *Store
	token string

	mu   sync.Mutex
	fwds map[string]*Fwd

	sftpMu sync.Mutex
	sftps  map[string]*sftpConn

	trMu      sync.Mutex
	transfers []*Transfer

	lock lockState
	tray *tray
	srv  *http.Server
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
	startHidden := false
	for _, a := range os.Args[1:] {
		startHidden = startHidden || a == "--tray"
	}
	baseURL := fmt.Sprintf("http://127.0.0.1:%d/", appPort)
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", appPort))
	if err != nil {
		cl := http.Client{Timeout: 2 * time.Second}
		if r, e := cl.Get(baseURL + "ping"); e == nil {
			b, _ := io.ReadAll(r.Body)
			r.Body.Close()
			if string(b) == appSig {
				if startHidden { // dijalankan Windows saat login padahal sudah jalan
					return
				}
				if !showRunning(baseURL) {
					openBrowser(baseURL)
				}
				return
			}
		}
		showError(fmt.Sprintf("Port %d dipakai program lain, %s tidak bisa jalan.", appPort, windowTitle))
		os.Exit(1)
	}

	os.MkdirAll(configDir(), 0o700)
	if f, err := os.OpenFile(filepath.Join(configDir(), "log.txt"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
		log.SetOutput(f)
	}
	store, err := LoadStore()
	if err != nil {
		showError("Gagal membaca data: " + err.Error())
		os.Exit(1)
	}
	app := &App{store: store, token: randomHex(16), fwds: map[string]*Fwd{}, sftps: map[string]*sftpConn{}}
	app.lock.locked = app.hasPin()
	app.lock.lastSeen = time.Now()
	var startWin bool
	store.Read(func(d *Data) { startWin = d.Settings.StartWithWindows })
	if startWin { // perbarui jalur exe bila aplikasi dipindah
		applyStartWithWindows(true)
	}
	go cleanupOldExe()
	go app.sftpJanitor()
	go app.lockJanitor()

	log.Printf("%s %s jalan di %s", windowTitle, appVersion, baseURL)
	srv := &http.Server{Handler: app.routes(), ReadHeaderTimeout: 10 * time.Second}
	app.srv = srv
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()

	if os.Getenv("DBTUNNEL_HEADLESS") != "" { // untuk pengujian otomatis
		app.startRemembered()
		select {}
	}
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus: true,
		DataPath:  filepath.Join(configDir(), "webview"),
		WindowOptions: webview2.WindowOptions{
			Title: windowTitle, Width: 1360, Height: 880, IconId: 1, Center: true,
		},
	})
	if w == nil {
		log.Printf("WebView2 tidak tersedia, membuka browser")
		openBrowser(baseURL)
		select {}
	}
	hwnd := uintptr(w.Window())
	if startHidden {
		procShowWindow.Call(hwnd, swHide)
	}
	app.tray = app.attachTray(hwnd)
	app.startRemembered() // setelah tray ada, supaya notifikasi gagal bisa tampil
	w.Navigate(baseURL)
	w.Run()
	w.Destroy()
	app.shutdown()
	log.Printf("%s ditutup (jendela)", windowTitle)
}

func (a *App) shutdown() {
	if a.tray != nil {
		a.tray.remove()
	}
	a.stopAllForwards()
	a.sftpMu.Lock()
	for id, sc := range a.sftps {
		sc.c.Close()
		sc.ssh.Close()
		delete(a.sftps, id)
	}
	a.sftpMu.Unlock()
}

// ---------------------------------------------------------------- HTTP dasar

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"ok": false, "error": msg})
}

// token boleh lewat query ?t= hanya untuk yang tak bisa memakai header (WebSocket, unduhan).
var tokenInQuery = map[string]bool{"/api/term": true, "/api/fs/download": true, "/api/keys/export": true}

// guard: hanya dari halaman aplikasi ini (cegah DNS-rebinding & CSRF) + token per-jalan untuk API.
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
		if strings.HasPrefix(r.URL.Path, "/api/") {
			tok := r.Header.Get("X-Token")
			if tok == "" && tokenInQuery[r.URL.Path] {
				tok = r.URL.Query().Get("t")
			}
			if subtle.ConstantTimeCompare([]byte(tok), []byte(a.token)) != 1 {
				fail(w, http.StatusUnauthorized, "token tidak sah — muat ulang halaman")
				return
			}
			if !a.lockGuard(w, r) {
				return
			}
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
	static, _ := fs.Sub(webFS, "web")
	files := http.FileServerFS(static)

	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, page)
	})
	mux.Handle("GET /app.css", files)
	mux.Handle("GET /js/", files)
	mux.Handle("GET /vendor/", files)
	mux.HandleFunc("GET /ping", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, appSig) })
	// Dipanggil instance kedua (exe diklik lagi): munculkan jendela dari thread UI-nya sendiri.
	// Mencari jendela berdasarkan judul tidak andal — jendela Explorer pun bisa berjudul "DB Tunnel".
	mux.HandleFunc("POST /show", func(w http.ResponseWriter, r *http.Request) {
		if a.tray == nil {
			http.Error(w, "tanpa jendela", http.StatusNotFound)
			return
		}
		procPostMessage.Call(a.tray.hwnd, a.tray.showMsg, 0, 0)
		io.WriteString(w, appSig)
	})
	mux.HandleFunc("GET /api/term", a.handleTerm)

	a.apiRoutes(mux)
	a.fileRoutes(mux)
	a.lockRoutes(mux)
	a.toolRoutes(mux)
	a.updateRoutes(mux)
	return a.guard(mux)
}
