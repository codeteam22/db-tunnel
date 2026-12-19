package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Semua rahasia (password, kunci privat, passphrase) hanya polos di memori.
// Di disk dienkripsi DPAPI → hanya bisa dibuka akun Windows yang sama.

type Host struct {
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
	TunnelOnly  bool   `json:"tunnelOnly"` // khusus port forward: tanpa Terminal/SFTP/Dasbor/Multi-Eksekusi
	PasswordEnc string `json:"passwordEnc,omitempty"`
	Password    string `json:"-"`
}

type Key struct {
	ID            string `json:"id"`
	Label         string `json:"label"`
	Type          string `json:"type"`
	Public        string `json:"public"`
	Fingerprint   string `json:"fingerprint"`
	CreatedAt     int64  `json:"createdAt"`
	PrivateEnc    string `json:"privateEnc,omitempty"`
	PassphraseEnc string `json:"passphraseEnc,omitempty"`
	Private       string `json:"-"`
	Passphrase    string `json:"-"`
}

type Identity struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	User        string `json:"user"`
	KeyID       string `json:"keyId"`
	PasswordEnc string `json:"passwordEnc,omitempty"`
	Password    string `json:"-"`
}

type Forward struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	HostID     string `json:"hostId"`
	Type       string `json:"type"` // local | remote | dynamic
	BindHost   string `json:"bindHost"`
	BindPort   int    `json:"bindPort"`
	TargetHost string `json:"targetHost"`
	TargetPort int    `json:"targetPort"`
	AutoStart  bool   `json:"autoStart"`
	Note       string `json:"note"`
}

type Snippet struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Command string `json:"command"`
}

type KnownHost struct {
	Addr        string `json:"addr"`
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint"`
	AddedAt     int64  `json:"addedAt"`
}

type Settings struct {
	FontSize        int    `json:"fontSize"`
	FontFamily      string `json:"fontFamily"`
	Theme           string `json:"theme"`
	CursorStyle     string `json:"cursorStyle"`
	CursorBlink     bool   `json:"cursorBlink"`
	Scrollback      int    `json:"scrollback"`
	CopyOnSelect    bool   `json:"copyOnSelect"`
	RightClickPaste bool   `json:"rightClickPaste"`
	KeepAlive       int    `json:"keepAlive"`

	// sejak v3
	CloseToTray      bool     `json:"closeToTray"`      // tombol ✕ = sembunyikan ke tray, forward tetap jalan
	StartWithWindows bool     `json:"startWithWindows"` // HKCU\...\Run, mulai tersembunyi di tray
	RememberActive   bool     `json:"rememberActive"`   // forward yang aktif saat ditutup dinyalakan lagi
	NotifyDrop       bool     `json:"notifyDrop"`       // notifikasi Windows saat forward putus / gagal
	SessionLog       bool     `json:"sessionLog"`       // rekam keluaran terminal ke berkas
	SessionLogDir    string   `json:"sessionLogDir"`
	AutoUpdateCheck  bool     `json:"autoUpdateCheck"`
	DashHosts        []string `json:"dashHosts"`
}

func defaultSettings() Settings {
	return Settings{FontSize: 14, FontFamily: `"Cascadia Mono", Consolas, monospace`, Theme: "budut",
		CursorStyle: "block", CursorBlink: true, Scrollback: 10000, RightClickPaste: true, KeepAlive: 20,
		CloseToTray: true, RememberActive: true, NotifyDrop: true, AutoUpdateCheck: true}
}

type Data struct {
	Version    int         `json:"version"`
	Hosts      []Host      `json:"hosts"`
	Keys       []Key       `json:"keys"`
	Identities []Identity  `json:"identities"`
	Forwards   []Forward   `json:"forwards"`
	Snippets   []Snippet   `json:"snippets"`
	KnownHosts []KnownHost `json:"knownHosts"`
	Settings   Settings    `json:"settings"`

	Active      []string `json:"active"`                // forward yang terakhir dinyalakan pengguna
	LockHash    string   `json:"lockHash,omitempty"`    // bcrypt PIN; kosong = tanpa kunci
	LockMinutes int      `json:"lockMinutes,omitempty"` // kunci otomatis setelah diam N menit (0 = tidak)
}

func (d *Data) host(id string) *Host {
	for i := range d.Hosts {
		if d.Hosts[i].ID == id {
			return &d.Hosts[i]
		}
	}
	return nil
}

func (d *Data) key(id string) *Key {
	for i := range d.Keys {
		if d.Keys[i].ID == id {
			return &d.Keys[i]
		}
	}
	return nil
}

func (d *Data) identity(id string) *Identity {
	for i := range d.Identities {
		if d.Identities[i].ID == id {
			return &d.Identities[i]
		}
	}
	return nil
}

func (d *Data) forward(id string) *Forward {
	for i := range d.Forwards {
		if d.Forwards[i].ID == id {
			return &d.Forwards[i]
		}
	}
	return nil
}

func (d *Data) known(addr string) *KnownHost {
	for i := range d.KnownHosts {
		if d.KnownHosts[i].Addr == addr {
			return &d.KnownHosts[i]
		}
	}
	return nil
}

// removeByID membuang elemen ber-ID dari slice apa pun.
func removeByID[T any](list []T, id string, getID func(T) string) ([]T, bool) {
	for i, v := range list {
		if getID(v) == id {
			return append(list[:i], list[i+1:]...), true
		}
	}
	return list, false
}

type Store struct {
	mu   sync.Mutex
	path string
	d    Data
}

func configDir() string {
	d, err := os.UserConfigDir()
	if err != nil {
		d = "."
	}
	return filepath.Join(d, appName)
}

func LoadStore() (*Store, error) {
	dir := configDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "data.json")}
	b, err := os.ReadFile(s.path)
	switch {
	case err == nil:
		if err := json.Unmarshal(b, &s.d); err != nil {
			return nil, fmt.Errorf("data.json rusak: %w", err)
		}
		s.decrypt()
	case errors.Is(err, os.ErrNotExist):
		s.d = Data{Version: 3, Settings: defaultSettings()}
		v1 := filepath.Join(dir, "servers.json")
		if err := s.migrateV1(v1); err != nil {
			return nil, fmt.Errorf("migrasi servers.json: %w", err)
		}
		if err := s.saveLocked(); err != nil {
			return nil, err
		}
		if _, err := os.Stat(v1); err == nil {
			os.Rename(v1, v1+".v1.bak")
		}
	default:
		return nil, err
	}
	def := defaultSettings()
	st := &s.d.Settings
	if s.d.Version < 3 { // fitur baru menyala bawaan untuk data lama
		st.CloseToTray, st.RememberActive, st.NotifyDrop, st.AutoUpdateCheck = true, true, true, true
		for _, f := range s.d.Forwards {
			if f.AutoStart {
				s.d.Active = append(s.d.Active, f.ID)
			}
		}
		s.d.Version = 3
		if err := s.saveLocked(); err != nil {
			return nil, err
		}
	}
	if st.FontSize == 0 {
		st.FontSize = def.FontSize
	}
	if st.FontFamily == "" {
		st.FontFamily = def.FontFamily
	}
	if st.Theme == "" {
		st.Theme = def.Theme
	}
	if st.CursorStyle == "" {
		st.CursorStyle = def.CursorStyle
	}
	if st.Scrollback == 0 {
		st.Scrollback = def.Scrollback
	}
	if st.KeepAlive == 0 {
		st.KeepAlive = def.KeepAlive
	}
	return s, nil
}

func (s *Store) decrypt() {
	for i := range s.d.Hosts {
		s.d.Hosts[i].Password, _ = unprotect(s.d.Hosts[i].PasswordEnc)
	}
	for i := range s.d.Keys {
		s.d.Keys[i].Private, _ = unprotect(s.d.Keys[i].PrivateEnc)
		s.d.Keys[i].Passphrase, _ = unprotect(s.d.Keys[i].PassphraseEnc)
	}
	for i := range s.d.Identities {
		s.d.Identities[i].Password, _ = unprotect(s.d.Identities[i].PasswordEnc)
	}
}

func (s *Store) saveLocked() error {
	var err error
	enc := func(dst *string, plain string) {
		if err == nil {
			*dst, err = protect(plain)
		}
	}
	for i := range s.d.Hosts {
		enc(&s.d.Hosts[i].PasswordEnc, s.d.Hosts[i].Password)
	}
	for i := range s.d.Keys {
		enc(&s.d.Keys[i].PrivateEnc, s.d.Keys[i].Private)
		enc(&s.d.Keys[i].PassphraseEnc, s.d.Keys[i].Passphrase)
	}
	for i := range s.d.Identities {
		enc(&s.d.Identities[i].PasswordEnc, s.d.Identities[i].Password)
	}
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(&s.d, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Read memberi akses baca ke data (jangan simpan pointer di luar fn).
func (s *Store) Read(fn func(d *Data)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.d)
}

// Update mengubah data lalu menyimpan. fn wajib memvalidasi SEBELUM mengubah.
func (s *Store) Update(fn func(d *Data) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := fn(&s.d); err != nil {
		return err
	}
	return s.saveLocked()
}

// ---------------------------------------------------------------- migrasi v1 (servers.json)

type v1Server struct {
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
	PasswordEnc string `json:"passwordEnc"`
	KeyPassEnc  string `json:"keyPassEnc"`
}

func (s *Store) migrateV1(path string) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var old []v1Server
	if err := json.Unmarshal(b, &old); err != nil {
		return err
	}
	now := time.Now().Unix()
	for _, v := range old {
		h := Host{ID: randomHex(8), Name: v.Name, Group: "Tunnel DB", Address: v.SSHHost, Port: v.SSHPort, User: v.SSHUser}
		h.Password, _ = unprotect(v.PasswordEnc)
		if v.KeyPath != "" {
			if pemData, err := os.ReadFile(v.KeyPath); err == nil {
				pass, _ := unprotect(v.KeyPassEnc)
				if typ, pub, fp, err := keyInfo(string(pemData), pass); err == nil {
					k := Key{ID: randomHex(8), Label: filepath.Base(v.KeyPath), Type: typ, Public: pub, Fingerprint: fp,
						CreatedAt: now, Private: string(pemData), Passphrase: pass}
					s.d.Keys = append(s.d.Keys, k)
					h.KeyID = k.ID
				}
			}
		}
		s.d.Hosts = append(s.d.Hosts, h)
		target := v.RemoteHost
		if target == "" {
			target = "127.0.0.1"
		}
		s.d.Forwards = append(s.d.Forwards, Forward{ID: randomHex(8), Label: v.Name, HostID: h.ID, Type: "local",
			BindHost: "127.0.0.1", BindPort: v.LocalPort, TargetHost: target, TargetPort: v.RemotePort, AutoStart: v.AutoStart, Note: v.DbUser})
		addr := fmt.Sprintf("%s:%d", v.SSHHost, v.SSHPort)
		if v.HostKey != "" && s.d.known(addr) == nil {
			s.d.KnownHosts = append(s.d.KnownHosts, KnownHost{Addr: addr, Type: "ecdsa-sha2-nistp256", Fingerprint: v.HostKey, AddedAt: now})
		}
	}
	return nil
}
