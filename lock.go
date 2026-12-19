package main

// Kunci aplikasi dengan PIN. Saat terkunci, semua API ditolak (423) kecuali buka kunci —
// port forward tetap jalan (SQLyog tidak putus), tapi terminal/SFTP/kunci tak bisa disentuh.

import (
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

type lockState struct {
	mu        sync.Mutex
	locked    bool
	fails     int
	waitUntil time.Time
	lastSeen  time.Time
}

// API yang tetap boleh saat terkunci.
var lockFree = map[string]bool{"/api/lock/status": true, "/api/lock/unlock": true, "/api/clientlog": true}

// API yang tidak dihitung sebagai aktivitas pengguna (polling otomatis).
var lockPassive = map[string]bool{"/api/forwards/status": true, "/api/transfers": true, "/api/log": true, "/api/lock/status": true, "/api/update/check": true}

func (a *App) hasPin() (v bool) {
	a.store.Read(func(d *Data) { v = d.LockHash != "" })
	return
}

func (a *App) isLocked() bool {
	a.lock.mu.Lock()
	defer a.lock.mu.Unlock()
	return a.lock.locked
}

func (a *App) lockNow() {
	if !a.hasPin() {
		return
	}
	a.lock.mu.Lock()
	if !a.lock.locked {
		log.Printf("aplikasi dikunci")
	}
	a.lock.locked = true
	a.lock.mu.Unlock()
}

func (a *App) touch() {
	a.lock.mu.Lock()
	a.lock.lastSeen = time.Now()
	a.lock.mu.Unlock()
}

// lockJanitor mengunci otomatis setelah diam LockMinutes menit.
func (a *App) lockJanitor() {
	for range time.Tick(15 * time.Second) {
		var mins int
		var pin bool
		a.store.Read(func(d *Data) { mins, pin = d.LockMinutes, d.LockHash != "" })
		if !pin || mins <= 0 {
			continue
		}
		a.lock.mu.Lock()
		idle := time.Since(a.lock.lastSeen)
		a.lock.mu.Unlock()
		if idle > time.Duration(mins)*time.Minute {
			a.lockNow()
		}
	}
}

// lockGuard dipanggil guard untuk tiap /api/*: true = permintaan boleh lanjut.
func (a *App) lockGuard(w http.ResponseWriter, r *http.Request) bool {
	if !lockPassive[r.URL.Path] {
		a.touch()
	}
	if lockFree[r.URL.Path] || !a.isLocked() {
		return true
	}
	writeJSON(w, http.StatusLocked, map[string]any{"ok": false, "locked": true, "error": "Aplikasi terkunci — masukkan PIN"})
	return false
}

func validPin(p string) bool {
	return utf8.RuneCountInString(p) >= 4 && len(p) <= 64 && strings.TrimSpace(p) == p
}

func (a *App) lockRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/lock/status", func(w http.ResponseWriter, r *http.Request) {
		var mins int
		a.store.Read(func(d *Data) { mins = d.LockMinutes })
		a.lock.mu.Lock()
		wait := max(0, int(time.Until(a.lock.waitUntil).Seconds()+0.99))
		locked := a.lock.locked
		a.lock.mu.Unlock()
		ok(w, "locked", locked, "hasPin", a.hasPin(), "minutes", mins, "wait", wait)
	})

	mux.HandleFunc("POST /api/lock/unlock", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Pin string }
		decodeJSON(r, &in)
		a.lock.mu.Lock()
		if wait := time.Until(a.lock.waitUntil); wait > 0 {
			a.lock.mu.Unlock()
			writeJSON(w, http.StatusTooManyRequests, map[string]any{"ok": false, "error": "Terlalu banyak percobaan. Tunggu " + wait.Round(time.Second).String(), "wait": int(wait.Seconds() + 0.99)})
			return
		}
		a.lock.mu.Unlock()
		var hash string
		a.store.Read(func(d *Data) { hash = d.LockHash })
		if hash == "" || bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Pin)) == nil {
			a.lock.mu.Lock()
			a.lock.locked, a.lock.fails, a.lock.lastSeen = false, 0, time.Now()
			a.lock.mu.Unlock()
			log.Printf("kunci dibuka")
			ok(w)
			return
		}
		time.Sleep(600 * time.Millisecond)
		a.lock.mu.Lock()
		a.lock.fails++
		n := a.lock.fails
		if n >= 5 {
			a.lock.waitUntil = time.Now().Add(time.Duration(30*(n-4)) * time.Second)
		}
		a.lock.mu.Unlock()
		log.Printf("PIN salah (%d×)", n)
		fail(w, 403, "PIN salah")
	})

	// sinyal aktivitas dari UI (lockGuard sudah mencatatnya)
	mux.HandleFunc("POST /api/lock/ping", func(w http.ResponseWriter, r *http.Request) { ok(w) })

	mux.HandleFunc("POST /api/lock/now", func(w http.ResponseWriter, r *http.Request) {
		if !a.hasPin() {
			fail(w, 409, "Buat PIN dulu di Setelan")
			return
		}
		a.lockNow()
		ok(w)
	})

	// set / ganti / hapus PIN. PIN lama wajib bila sudah ada.
	mux.HandleFunc("POST /api/lock/set", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Current, Pin string
			Remove       bool
			Minutes      *int
		}
		if err := decodeJSON(r, &in); err != nil {
			fail(w, 400, "data tidak valid")
			return
		}
		var hash string
		a.store.Read(func(d *Data) { hash = d.LockHash })
		needCurrent := hash != "" && (in.Remove || in.Pin != "")
		if needCurrent && bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Current)) != nil {
			time.Sleep(600 * time.Millisecond)
			fail(w, 403, "PIN saat ini salah")
			return
		}
		var newHash []byte
		if in.Pin != "" {
			if !validPin(in.Pin) {
				fail(w, 422, "PIN minimal 4 karakter, tanpa spasi di awal/akhir")
				return
			}
			var err error
			if newHash, err = bcrypt.GenerateFromPassword([]byte(in.Pin), 11); err != nil {
				fail(w, 500, err.Error())
				return
			}
		}
		err := a.store.Update(func(d *Data) error {
			switch {
			case in.Remove:
				d.LockHash = ""
			case newHash != nil:
				d.LockHash = string(newHash)
			}
			if in.Minutes != nil {
				d.LockMinutes = max(0, min(*in.Minutes, 24*60))
			}
			return nil
		})
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		switch {
		case in.Remove:
			log.Printf("PIN dihapus")
		case newHash != nil:
			log.Printf("PIN diatur")
		}
		ok(w)
	})
}
