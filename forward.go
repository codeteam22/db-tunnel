package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
)

// Fwd = satu port forward yang sedang berjalan.
//
//	local   : 127.0.0.1:BindPort (laptop)  ──SSH──► TargetHost:TargetPort (dari sisi server)
//	remote  : BindHost:BindPort (di server) ──SSH──► TargetHost:TargetPort (dari sisi laptop)
//	dynamic : SOCKS5 di 127.0.0.1:BindPort (laptop), tujuan ditentukan aplikasi klien
type Fwd struct {
	f      Forward
	app    *App
	ctx    context.Context
	cancel context.CancelFunc
	ln     net.Listener

	mu      sync.Mutex
	state   string // connecting | on | error | off
	errMsg  string
	client  *ssh.Client
	since   time.Time
	info    string
	conns   atomic.Int32
	total   atomic.Int64
	stopped atomic.Bool
}

type FwdStatus struct {
	State string `json:"state"`
	Error string `json:"error"`
	Since int64  `json:"since"`
	Info  string `json:"info"`
	Conns int32  `json:"conns"`
	Total int64  `json:"total"`
}

func (a *App) newFwd(f Forward) (*Fwd, error) {
	ctx, cancel := context.WithCancel(context.Background())
	t := &Fwd{f: f, app: a, ctx: ctx, cancel: cancel, state: "connecting"}
	if f.Type != "remote" {
		bind := f.BindHost
		if bind == "" {
			bind = "127.0.0.1"
		}
		ln, err := net.Listen("tcp", net.JoinHostPort(bind, strconv.Itoa(f.BindPort)))
		if err != nil {
			cancel()
			return nil, fmt.Errorf("port lokal %d sudah dipakai program lain (MySQL lokal / forward lain?)", f.BindPort)
		}
		t.ln = ln
		go t.acceptLocal()
	}
	go t.sshLoop()
	return t, nil
}

func (t *Fwd) Stop() {
	if t.stopped.Swap(true) {
		return
	}
	t.cancel()
	if t.ln != nil {
		t.ln.Close()
	}
	t.mu.Lock()
	if t.client != nil {
		t.client.Close()
	}
	t.mu.Unlock()
}

func (t *Fwd) stopWith(msg string) {
	t.Stop()
	t.mu.Lock()
	t.state, t.errMsg = "off", msg
	t.mu.Unlock()
	log.Printf("[forward %s] dihentikan: %s", t.f.Label, msg)
}

func (t *Fwd) set(state, msg string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.stopped.Load() {
		t.state, t.errMsg = state, msg
	}
}

func (t *Fwd) Status() FwdStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	st := FwdStatus{State: t.state, Error: t.errMsg, Info: t.info, Conns: t.conns.Load(), Total: t.total.Load()}
	if t.stopped.Load() && t.state != "off" {
		st.State, st.Error = "off", ""
	}
	if st.State == "on" {
		st.Since = t.since.Unix()
	}
	return st
}

func (t *Fwd) sleep(d time.Duration) bool {
	select {
	case <-t.ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

func (t *Fwd) sshLoop() {
	backoff := 2 * time.Second
	probed, dropped, failStreak := false, false, 0
	for t.ctx.Err() == nil {
		t.set("connecting", "")
		c, err := t.app.dialHost(t.ctx, t.f.HostID)
		if err != nil {
			if t.ctx.Err() != nil {
				return
			}
			msg, fatal := humanErr(err)
			log.Printf("[forward %s] gagal: %v", t.f.Label, err)
			if fatal {
				t.stopWith(msg)
				t.app.notify(t.f.Label+" dihentikan", msg, niifError)
				return
			}
			if failStreak++; failStreak == 1 && !dropped {
				t.app.notify(t.f.Label+" gagal tersambung", msg+" Dicoba lagi otomatis.", niifWarning)
			}
			t.set("error", fmt.Sprintf("%s Mencoba lagi dalam %d detik…", msg, int(backoff.Seconds())))
			if !t.sleep(backoff) {
				return
			}
			backoff = min(backoff*2, 30*time.Second)
			continue
		}
		backoff = 2 * time.Second

		if t.f.Type == "remote" {
			bind := t.f.BindHost
			if bind == "" {
				bind = "127.0.0.1"
			}
			rl, err := c.Listen("tcp", net.JoinHostPort(bind, strconv.Itoa(t.f.BindPort)))
			if err != nil {
				c.Close()
				t.stopWith(fmt.Sprintf("Server menolak membuka port %s:%d (%v). Port mungkin terpakai, atau sshd tidak mengizinkan (AllowTcpForwarding / GatewayPorts).", bind, t.f.BindPort, err))
				t.app.notify(t.f.Label+" dihentikan", "Server menolak membuka port remote.", niifError)
				return
			}
			go t.acceptRemote(rl)
		}

		t.mu.Lock()
		if t.stopped.Load() {
			t.mu.Unlock()
			c.Close()
			return
		}
		t.client, t.state, t.errMsg, t.since = c, "on", "", time.Now()
		t.mu.Unlock()
		log.Printf("[forward %s] aktif", t.f.Label)
		if dropped || failStreak > 0 {
			t.app.notify(t.f.Label+" tersambung lagi", fmt.Sprintf("Port %d kembali aktif.", t.f.BindPort), niifInfo)
		}
		dropped, failStreak = false, 0
		if !probed && t.f.Type == "local" {
			probed = true
			go t.probe(c)
		}

		kctx, kcancel := context.WithCancel(t.ctx)
		go keepAlive(kctx, c, t.app.keepAliveEvery())
		done := make(chan struct{})
		go func() { c.Wait(); close(done) }()
		select {
		case <-t.ctx.Done():
			kcancel()
			c.Close()
			return
		case <-done:
		}
		kcancel()
		t.mu.Lock()
		t.client = nil
		t.mu.Unlock()
		log.Printf("[forward %s] SSH putus, menyambung ulang", t.f.Label)
		if !dropped {
			dropped = true
			t.app.notify(t.f.Label+" terputus", "Koneksi SSH putus — menyambung ulang otomatis…", niifWarning)
		}
		t.set("connecting", "Koneksi SSH terputus — menyambung ulang…")
		if !t.sleep(time.Second) {
			return
		}
	}
}

func (t *Fwd) waitClient(d time.Duration) *ssh.Client {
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

func (t *Fwd) acceptLocal() {
	for {
		l, err := t.ln.Accept()
		if err != nil {
			return
		}
		if t.f.Type == "dynamic" {
			go t.handleSocks(l)
		} else {
			go t.handleLocal(l, net.JoinHostPort(t.f.TargetHost, strconv.Itoa(t.f.TargetPort)))
		}
	}
}

func (t *Fwd) dialRemote(c *ssh.Client, target string) (net.Conn, error) {
	r, err := c.Dial("tcp", target)
	if err != nil {
		var oe *ssh.OpenChannelError
		if !errors.As(err, &oe) { // bukan ditolak server → SSH rusak, paksa sambung ulang
			c.Close()
		}
	}
	return r, err
}

func (t *Fwd) handleLocal(local net.Conn, target string) {
	defer local.Close()
	c := t.waitClient(20 * time.Second)
	if c == nil {
		return
	}
	remote, err := t.dialRemote(c, target)
	if err != nil {
		log.Printf("[forward %s] buka %s gagal: %v", t.f.Label, target, err)
		return
	}
	t.pipe(local, remote)
}

func (t *Fwd) handleSocks(local net.Conn) {
	defer local.Close()
	target, err := socks5Handshake(local)
	if err != nil {
		return
	}
	c := t.waitClient(20 * time.Second)
	if c == nil {
		local.Write([]byte{5, 1, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	remote, err := t.dialRemote(c, target)
	if err != nil {
		local.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	local.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
	t.pipe(local, remote)
}

func (t *Fwd) acceptRemote(rl net.Listener) {
	go func() { <-t.ctx.Done(); rl.Close() }()
	target := net.JoinHostPort(t.f.TargetHost, strconv.Itoa(t.f.TargetPort))
	for {
		rc, err := rl.Accept()
		if err != nil {
			return
		}
		go func() {
			defer rc.Close()
			lc, err := net.DialTimeout("tcp", target, 10*time.Second)
			if err != nil {
				log.Printf("[forward %s] tujuan lokal %s gagal: %v", t.f.Label, target, err)
				return
			}
			t.pipe(rc, lc)
		}()
	}
}

func (t *Fwd) pipe(a, b net.Conn) {
	t.conns.Add(1)
	t.total.Add(1)
	defer t.conns.Add(-1)
	pipe(a, b)
}

func pipe(a, b net.Conn) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { io.Copy(a, b); a.Close(); wg.Done() }()
	go func() { io.Copy(b, a); b.Close(); wg.Done() }()
	wg.Wait()
}

// socks5Handshake: SOCKS5 tanpa autentikasi, hanya CONNECT. Mengembalikan "host:port" tujuan.
func socks5Handshake(c net.Conn) (string, error) {
	c.SetDeadline(time.Now().Add(15 * time.Second))
	defer c.SetDeadline(time.Time{})
	buf := make([]byte, 262)
	if _, err := io.ReadFull(c, buf[:2]); err != nil || buf[0] != 5 {
		return "", errors.New("bukan SOCKS5")
	}
	if _, err := io.ReadFull(c, buf[:int(buf[1])]); err != nil {
		return "", err
	}
	c.Write([]byte{5, 0})
	if _, err := io.ReadFull(c, buf[:4]); err != nil {
		return "", err
	}
	if buf[1] != 1 {
		c.Write([]byte{5, 7, 0, 1, 0, 0, 0, 0, 0, 0})
		return "", errors.New("perintah SOCKS selain CONNECT")
	}
	var host string
	switch buf[3] {
	case 1:
		if _, err := io.ReadFull(c, buf[:4]); err != nil {
			return "", err
		}
		host = net.IP(buf[:4]).String()
	case 3:
		if _, err := io.ReadFull(c, buf[:1]); err != nil {
			return "", err
		}
		n := int(buf[0])
		if _, err := io.ReadFull(c, buf[:n]); err != nil {
			return "", err
		}
		host = string(buf[:n])
	case 4:
		if _, err := io.ReadFull(c, buf[:16]); err != nil {
			return "", err
		}
		host = net.IP(buf[:16]).String()
	default:
		return "", errors.New("tipe alamat SOCKS tidak dikenal")
	}
	if _, err := io.ReadFull(c, buf[:2]); err != nil {
		return "", err
	}
	return net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(buf[:2])))), nil
}

// probe membaca salam pembuka MySQL/MariaDB → kartu menampilkan "MariaDB 11.4 siap".
func (t *Fwd) probe(c *ssh.Client) {
	r, err := c.Dial("tcp", net.JoinHostPort(t.f.TargetHost, strconv.Itoa(t.f.TargetPort)))
	info := ""
	if err != nil {
		info = "⚠ Tujuan tidak bisa dibuka dari server: " + err.Error()
	} else {
		info = readGreeting(r)
		r.Close()
	}
	t.mu.Lock()
	t.info = info
	t.mu.Unlock()
}

func readGreeting(r net.Conn) string {
	r.SetReadDeadline(time.Now().Add(4 * time.Second))
	hdr := make([]byte, 4)
	if _, err := io.ReadFull(r, hdr); err != nil {
		return "" // bukan MySQL (mis. PostgreSQL/HTTP diam sampai klien bicara)
	}
	n := int(hdr[0]) | int(hdr[1])<<8 | int(hdr[2])<<16
	if n <= 0 || n > 4096 {
		return ""
	}
	p := make([]byte, n)
	if _, err := io.ReadFull(r, p); err != nil {
		return ""
	}
	if p[0] == 0xff && len(p) > 3 {
		code := binary.LittleEndian.Uint16(p[1:3])
		return fmt.Sprintf("⚠ Database menolak (%d): %s", code, strings.TrimLeft(string(p[3:]), "#0123456789"))
	}
	if p[0] != 0x0a {
		return ""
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

// ---------------------------------------------------------------- kontrol

func (a *App) startForward(id string) error {
	var f Forward
	ok := false
	a.store.Read(func(d *Data) {
		if p := d.forward(id); p != nil {
			f, ok = *p, true
		}
	})
	if !ok {
		return errors.New("port forward tidak ditemukan")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if t := a.fwds[id]; t != nil {
		t.Stop()
	}
	t, err := a.newFwd(f)
	if err != nil {
		delete(a.fwds, id)
		return err
	}
	a.fwds[id] = t
	return nil
}

func (a *App) stopForward(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if t := a.fwds[id]; t != nil {
		t.Stop()
		delete(a.fwds, id)
	}
}

func (a *App) forwardRunning(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	t := a.fwds[id]
	return t != nil && !t.stopped.Load()
}

func (a *App) forwardStatuses() map[string]FwdStatus {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := map[string]FwdStatus{}
	for id, t := range a.fwds {
		out[id] = t.Status()
	}
	return out
}

func (a *App) stopAllForwards() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for id, t := range a.fwds {
		t.Stop()
		delete(a.fwds, id)
	}
}

// rememberActive mencatat forward yang dinyalakan/dimatikan PENGGUNA (bukan saat aplikasi ditutup),
// supaya bisa dinyalakan lagi otomatis saat aplikasi dibuka.
func (a *App) rememberActive(id string, on bool) {
	a.store.Update(func(d *Data) error {
		out := d.Active[:0]
		for _, x := range d.Active {
			if x != id && d.forward(x) != nil {
				out = append(out, x)
			}
		}
		if on {
			out = append(out, id)
		}
		d.Active = out
		return nil
	})
}

// startRemembered menyalakan forward ber-AutoStart + (bila diaktifkan) yang terakhir aktif.
func (a *App) startRemembered() {
	var ids []string
	a.store.Read(func(d *Data) {
		seen := map[string]bool{}
		add := func(id string) {
			if !seen[id] && d.forward(id) != nil {
				seen[id] = true
				ids = append(ids, id)
			}
		}
		for _, f := range d.Forwards {
			if f.AutoStart {
				add(f.ID)
			}
		}
		if d.Settings.RememberActive {
			for _, id := range d.Active {
				add(id)
			}
		}
	})
	for _, id := range ids {
		if err := a.startForward(id); err != nil {
			log.Printf("menyalakan forward %s gagal: %v", id, err)
			var label string
			a.store.Read(func(d *Data) {
				if f := d.forward(id); f != nil {
					label = f.Label
				}
			})
			a.notify(label+" tidak bisa dinyalakan", err.Error(), niifError)
		}
	}
}
