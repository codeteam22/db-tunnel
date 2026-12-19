package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
)

// Tunnel = satu server yang sedang diaktifkan:
// 127.0.0.1:LocalPort (laptop) ──SSH──► RemoteHost:RemotePort (di server).
type Tunnel struct {
	cfg    ServerCfg
	store  *Store
	ctx    context.Context
	cancel context.CancelFunc
	ln     net.Listener

	mu      sync.Mutex
	state   string // connecting | on | error | off
	errMsg  string
	client  *ssh.Client
	since   time.Time
	dbInfo  string
	conns   atomic.Int32
	total   atomic.Int64
	stopped atomic.Bool
}

type hostKeyErr struct{ got, want string }

func (e *hostKeyErr) Error() string {
	return fmt.Sprintf("SIDIK JARI SERVER BERUBAH! tersimpan %s, sekarang %s. Bisa jadi serangan MITM atau server di-install ulang. Kalau yakin aman, tekan \"Reset sidik jari\" di Edit.", e.want, e.got)
}

var errFatal = errors.New("fatal")

func StartTunnel(cfg ServerCfg, store *Store) (*Tunnel, error) {
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.LocalPort)))
	if err != nil {
		return nil, fmt.Errorf("port lokal %d sudah dipakai program lain (MySQL lokal / tunnel lain?)", cfg.LocalPort)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t := &Tunnel{cfg: cfg, store: store, ctx: ctx, cancel: cancel, ln: ln, state: "connecting"}
	go t.acceptLoop()
	go t.sshLoop()
	return t, nil
}

func (t *Tunnel) Stop() {
	if t.stopped.Swap(true) {
		return
	}
	t.cancel()
	t.ln.Close()
	t.mu.Lock()
	if t.client != nil {
		t.client.Close()
	}
	t.mu.Unlock()
}

// stopWith menghentikan tunnel tapi pesan galatnya tetap ditampilkan.
func (t *Tunnel) stopWith(msg string) {
	t.Stop()
	t.mu.Lock()
	t.state, t.errMsg = "off", msg
	t.mu.Unlock()
	log.Printf("[%s] dihentikan: %s", t.cfg.Name, msg)
}

func (t *Tunnel) set(state, msg string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stopped.Load() {
		return
	}
	t.state, t.errMsg = state, msg
}

type TunnelStatus struct {
	State  string `json:"state"`
	Error  string `json:"error"`
	Since  int64  `json:"since"`
	DbInfo string `json:"dbInfo"`
	Conns  int32  `json:"conns"`
	Total  int64  `json:"total"`
}

func (t *Tunnel) Status() TunnelStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	st := TunnelStatus{State: t.state, Error: t.errMsg, DbInfo: t.dbInfo, Conns: t.conns.Load(), Total: t.total.Load()}
	if t.stopped.Load() && t.state != "off" { // dimatikan manual
		st.State, st.Error = "off", ""
	}
	if t.state == "on" {
		st.Since = t.since.Unix()
	}
	return st
}

// ---------------------------------------------------------------- SSH

func (t *Tunnel) authMethods() ([]ssh.AuthMethod, error) {
	var m []ssh.AuthMethod
	if t.cfg.KeyPath != "" {
		b, err := os.ReadFile(t.cfg.KeyPath)
		if err != nil {
			return nil, fmt.Errorf("kunci privat tidak bisa dibaca: %v", err)
		}
		signer, err := ssh.ParsePrivateKey(b)
		var pe *ssh.PassphraseMissingError
		if errors.As(err, &pe) {
			signer, err = ssh.ParsePrivateKeyWithPassphrase(b, []byte(t.cfg.KeyPass))
		}
		if err != nil {
			return nil, fmt.Errorf("kunci privat tidak valid / passphrase salah: %v", err)
		}
		m = append(m, ssh.PublicKeys(signer))
	}
	if pw := t.cfg.Password; pw != "" {
		m = append(m, ssh.Password(pw))
		// Banyak server (PAM) hanya menawarkan keyboard-interactive. Jawab SEKALI saja:
		// kalau ditanya lagi berarti password salah → berhenti, jangan memancing fail2ban.
		asked := false
		m = append(m, ssh.KeyboardInteractive(func(_, _ string, qs []string, _ []bool) ([]string, error) {
			if len(qs) == 0 {
				return nil, nil
			}
			if asked {
				return nil, errors.New("password ditolak")
			}
			asked = true
			ans := make([]string, len(qs))
			for i := range qs {
				ans[i] = pw
			}
			return ans, nil
		}))
	}
	if len(m) == 0 {
		return nil, errors.New("isi password atau kunci privat SSH")
	}
	return m, nil
}

func (t *Tunnel) dial() (*ssh.Client, error) {
	auth, err := t.authMethods()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errFatal, err)
	}
	cfg := &ssh.ClientConfig{
		User:    t.cfg.SSHUser,
		Auth:    auth,
		Timeout: 15 * time.Second,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			fp := ssh.FingerprintSHA256(key)
			if t.cfg.HostKey == "" { // percaya pada koneksi pertama, lalu dikunci
				t.cfg.HostKey = fp
				t.store.SetHostKey(t.cfg.ID, fp)
				log.Printf("[%s] sidik jari host disimpan: %s", t.cfg.Name, fp)
				return nil
			}
			if fp != t.cfg.HostKey {
				return &hostKeyErr{got: fp, want: t.cfg.HostKey}
			}
			return nil
		},
	}
	addr := net.JoinHostPort(t.cfg.SSHHost, strconv.Itoa(t.cfg.SSHPort))
	d := net.Dialer{Timeout: 15 * time.Second, KeepAlive: 15 * time.Second}
	conn, err := d.DialContext(t.ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	conn.SetDeadline(time.Now().Add(30 * time.Second))
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		conn.Close()
		return nil, err
	}
	conn.SetDeadline(time.Time{})
	return ssh.NewClient(c, chans, reqs), nil
}

func humanErr(err error) (msg string, fatal bool) {
	var hk *hostKeyErr
	s := err.Error()
	switch {
	case errors.As(err, &hk):
		return hk.Error(), true
	case errors.Is(err, errFatal):
		return strings.TrimPrefix(s, "fatal: "), true
	case strings.Contains(s, "unable to authenticate"), strings.Contains(s, "password ditolak"):
		return "Login SSH ditolak (user / password / kunci salah). Tunnel dihentikan supaya IP Anda tidak diblokir fail2ban.", true
	case strings.Contains(s, "i/o timeout"), strings.Contains(s, "connectex: A connection attempt failed"):
		return "Server tidak menjawab (timeout). Cek IP & port SSH — atau IP Anda sedang diblokir fail2ban.", false
	case strings.Contains(s, "refused"):
		return "Port SSH menolak koneksi — port salah atau sshd mati.", false
	case strings.Contains(s, "no such host"):
		return "Nama host tidak dikenal.", false
	case strings.Contains(s, "EOF"), strings.Contains(s, "reset"):
		return "Koneksi diputus server saat login (" + s + ")", false
	}
	return s, false
}

func (t *Tunnel) sleep(d time.Duration) bool {
	select {
	case <-t.ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

func (t *Tunnel) sshLoop() {
	backoff := 2 * time.Second
	probed := false
	for t.ctx.Err() == nil {
		t.set("connecting", "")
		c, err := t.dial()
		if err != nil {
			if t.ctx.Err() != nil {
				return
			}
			msg, fatal := humanErr(err)
			log.Printf("[%s] gagal: %v", t.cfg.Name, err)
			if fatal {
				t.stopWith(msg)
				return
			}
			t.set("error", fmt.Sprintf("%s Mencoba lagi dalam %d detik…", msg, int(backoff.Seconds())))
			if !t.sleep(backoff) {
				return
			}
			backoff = min(backoff*2, 30*time.Second)
			continue
		}
		backoff = 2 * time.Second
		t.mu.Lock()
		if t.stopped.Load() {
			t.mu.Unlock()
			c.Close()
			return
		}
		t.client, t.state, t.errMsg, t.since = c, "on", "", time.Now()
		t.mu.Unlock()
		log.Printf("[%s] tersambung ke %s@%s:%d", t.cfg.Name, t.cfg.SSHUser, t.cfg.SSHHost, t.cfg.SSHPort)
		if !probed {
			probed = true
			go t.probeDB(c)
		}

		done := make(chan struct{})
		go func() { c.Wait(); close(done) }()
		tick := time.NewTicker(20 * time.Second)
	wait:
		for {
			select {
			case <-t.ctx.Done():
				tick.Stop()
				c.Close()
				return
			case <-done:
				break wait
			case <-tick.C:
				errc := make(chan error, 1)
				go func() { _, _, err := c.SendRequest("keepalive@openssh.com", true, nil); errc <- err }()
				select {
				case err := <-errc:
					if err != nil {
						c.Close()
					}
				case <-time.After(15 * time.Second):
					c.Close()
				}
			}
		}
		tick.Stop()
		t.mu.Lock()
		t.client = nil
		t.mu.Unlock()
		log.Printf("[%s] koneksi SSH putus, menyambung ulang", t.cfg.Name)
		t.set("connecting", "Koneksi SSH terputus — menyambung ulang…")
		if !t.sleep(time.Second) {
			return
		}
	}
}

// probeDB membaca salam pembuka MariaDB/MySQL lewat terowongan → tampil "MariaDB 11.4 siap".
func (t *Tunnel) probeDB(c *ssh.Client) {
	r, err := c.Dial("tcp", net.JoinHostPort(t.cfg.RemoteHost, strconv.Itoa(t.cfg.RemotePort)))
	info := ""
	if err != nil {
		info = "⚠ Database tidak bisa dibuka dari server: " + err.Error()
	} else {
		info = readGreeting(r)
		r.Close()
	}
	t.mu.Lock()
	t.dbInfo = info
	t.mu.Unlock()
}

func readGreeting(r net.Conn) string {
	r.SetReadDeadline(time.Now().Add(6 * time.Second))
	hdr := make([]byte, 4)
	if _, err := io.ReadFull(r, hdr); err != nil {
		return "⚠ Database tidak menjawab"
	}
	n := int(hdr[0]) | int(hdr[1])<<8 | int(hdr[2])<<16
	if n <= 0 || n > 4096 {
		return "⚠ Jawaban database tidak dikenal"
	}
	p := make([]byte, n)
	if _, err := io.ReadFull(r, p); err != nil {
		return "⚠ Database tidak menjawab"
	}
	if p[0] == 0xff && len(p) > 3 { // paket galat, mis. "Host is not allowed"
		code := binary.LittleEndian.Uint16(p[1:3])
		return fmt.Sprintf("⚠ Database menolak (%d): %s", code, strings.TrimLeft(string(p[3:]), "#0123456789"))
	}
	v := p[1:]
	if i := strings.IndexByte(string(v), 0); i >= 0 {
		v = v[:i]
	}
	ver := string(v)
	name := "MySQL"
	if strings.Contains(strings.ToLower(ver), "mariadb") {
		name = "MariaDB"
	}
	ver = strings.TrimPrefix(ver, "5.5.5-")
	if i := strings.Index(ver, "-"); i >= 0 {
		ver = ver[:i]
	}
	return name + " " + ver + " siap"
}

// ---------------------------------------------------------------- forward

func (t *Tunnel) acceptLoop() {
	for {
		l, err := t.ln.Accept()
		if err != nil {
			return
		}
		go t.handle(l)
	}
}

func (t *Tunnel) waitClient(d time.Duration) *ssh.Client {
	deadline := time.Now().Add(d)
	for {
		t.mu.Lock()
		c := t.client
		t.mu.Unlock()
		if c != nil || time.Now().After(deadline) || t.ctx.Err() != nil {
			return c
		}
		time.Sleep(150 * time.Millisecond)
	}
}

func (t *Tunnel) handle(local net.Conn) {
	defer local.Close()
	c := t.waitClient(20 * time.Second)
	if c == nil {
		return
	}
	remote, err := c.Dial("tcp", net.JoinHostPort(t.cfg.RemoteHost, strconv.Itoa(t.cfg.RemotePort)))
	if err != nil {
		log.Printf("[%s] buka kanal ke DB gagal: %v", t.cfg.Name, err)
		var oe *ssh.OpenChannelError
		if !errors.As(err, &oe) { // bukan ditolak server → koneksi SSH-nya rusak, paksa sambung ulang
			c.Close()
		}
		return
	}
	defer remote.Close()
	t.conns.Add(1)
	t.total.Add(1)
	defer t.conns.Add(-1)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { io.Copy(remote, local); remote.Close(); wg.Done() }()
	go func() { io.Copy(local, remote); local.Close(); wg.Done() }()
	wg.Wait()
}
