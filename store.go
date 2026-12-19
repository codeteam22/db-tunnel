package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

// ServerCfg = satu server yang dikelola. Password & passphrase hanya ada di
// memori dalam bentuk polos; di disk disimpan terenkripsi DPAPI (akun Windows ini).
type ServerCfg struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	SSHHost    string `json:"sshHost"`
	SSHPort    int    `json:"sshPort"`
	SSHUser    string `json:"sshUser"`
	KeyPath    string `json:"keyPath"`
	RemoteHost string `json:"remoteHost"`
	RemotePort int    `json:"remotePort"`
	DbUser     string `json:"dbUser"`
	LocalPort  int    `json:"localPort"`
	HostKey    string `json:"hostKey"`
	AutoStart  bool   `json:"autoStart"`

	PasswordEnc string `json:"passwordEnc,omitempty"`
	KeyPassEnc  string `json:"keyPassEnc,omitempty"`

	Password string `json:"-"`
	KeyPass  string `json:"-"`
}

type Store struct {
	mu      sync.Mutex
	path    string
	servers []*ServerCfg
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
	s := &Store{path: filepath.Join(dir, "servers.json")}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.servers); err != nil {
		return nil, fmt.Errorf("servers.json rusak: %w", err)
	}
	for _, c := range s.servers {
		c.Password, _ = unprotect(c.PasswordEnc)
		c.KeyPass, _ = unprotect(c.KeyPassEnc)
	}
	return s, nil
}

// saveLocked menulis ke berkas sementara lalu rename → berkas tak pernah setengah tertulis.
func (s *Store) saveLocked() error {
	for _, c := range s.servers {
		var err error
		if c.PasswordEnc, err = protect(c.Password); err != nil {
			return err
		}
		if c.KeyPassEnc, err = protect(c.KeyPass); err != nil {
			return err
		}
	}
	b, err := json.MarshalIndent(s.servers, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *Store) List() []ServerCfg {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]ServerCfg, 0, len(s.servers))
	for _, c := range s.servers {
		out = append(out, *c)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].LocalPort < out[j].LocalPort })
	return out
}

func (s *Store) Get(id string) (ServerCfg, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.servers {
		if c.ID == id {
			return *c, true
		}
	}
	return ServerCfg{}, false
}

// Put menambah (ID kosong) atau mengganti server.
func (s *Store) Put(c ServerCfg) (ServerCfg, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.LocalPort == 0 {
		c.LocalPort = 3307
		for _, o := range s.servers {
			if o.ID != c.ID && o.LocalPort >= c.LocalPort {
				c.LocalPort = o.LocalPort + 1
			}
		}
	}
	for _, o := range s.servers {
		if o.ID != c.ID && o.LocalPort == c.LocalPort {
			return c, fmt.Errorf("port lokal %d sudah dipakai server \"%s\"", c.LocalPort, o.Name)
		}
	}
	if c.ID == "" {
		c.ID = randomHex(8)
		cp := c
		s.servers = append(s.servers, &cp)
	} else {
		found := false
		for i, o := range s.servers {
			if o.ID == c.ID {
				cp := c
				s.servers[i] = &cp
				found = true
			}
		}
		if !found {
			return c, errors.New("server tidak ditemukan")
		}
	}
	return c, s.saveLocked()
}

func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, c := range s.servers {
		if c.ID == id {
			s.servers = append(s.servers[:i], s.servers[i+1:]...)
			return s.saveLocked()
		}
	}
	return errors.New("server tidak ditemukan")
}

func (s *Store) SetHostKey(id, fp string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.servers {
		if c.ID == id {
			c.HostKey = fp
			_ = s.saveLocked()
		}
	}
}
