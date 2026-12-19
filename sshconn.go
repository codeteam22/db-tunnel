package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

var errFatal = errors.New("fatal")

type hostKeyErr struct{ addr, got, want string }

func (e *hostKeyErr) Error() string {
	return fmt.Sprintf("SIDIK JARI SERVER %s BERUBAH! Tersimpan %s, sekarang %s. Bisa jadi penyadapan (MITM) atau server di-install ulang. Kalau yakin aman, hapus entrinya di menu Known Hosts lalu sambung lagi.", e.addr, e.want, e.got)
}

type authInfo struct{ user, password, keyPEM, keyPass string }

// authFor menggabungkan login host + identitas + kunci. Dipanggil di dalam Store.Read.
func (d *Data) authFor(h Host) (authInfo, error) {
	ai := authInfo{user: h.User, password: h.Password}
	keyID := h.KeyID
	if h.IdentityID != "" {
		id := d.identity(h.IdentityID)
		if id == nil {
			return ai, errors.New("identitas yang dipilih sudah dihapus")
		}
		if id.User != "" {
			ai.user = id.User
		}
		if id.Password != "" {
			ai.password = id.Password
		}
		if id.KeyID != "" {
			keyID = id.KeyID
		}
	}
	if keyID != "" {
		k := d.key(keyID)
		if k == nil {
			return ai, errors.New("kunci SSH yang dipilih sudah dihapus dari Keychain")
		}
		ai.keyPEM, ai.keyPass = k.Private, k.Passphrase
	}
	if ai.user == "" {
		return ai, errors.New("user SSH belum diisi")
	}
	return ai, nil
}

func authMethods(ai authInfo) ([]ssh.AuthMethod, error) {
	var m []ssh.AuthMethod
	if ai.keyPEM != "" {
		signer, err := ssh.ParsePrivateKey([]byte(ai.keyPEM))
		var pe *ssh.PassphraseMissingError
		if errors.As(err, &pe) {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(ai.keyPEM), []byte(ai.keyPass))
		}
		if err != nil {
			return nil, fmt.Errorf("kunci privat tidak valid / passphrase salah: %v", err)
		}
		m = append(m, ssh.PublicKeys(signer))
	}
	if pw := ai.password; pw != "" {
		m = append(m, ssh.Password(pw))
		// Server PAM sering hanya menawarkan keyboard-interactive. Jawab SEKALI:
		// ditanya lagi = password salah → berhenti, jangan memancing fail2ban.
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
		return nil, errors.New("isi password atau pilih kunci SSH")
	}
	return m, nil
}

// hostKeyCallback: percaya pada koneksi pertama (dicatat di Known Hosts), lalu dikunci.
func (a *App) hostKeyCallback(addr string) ssh.HostKeyCallback {
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		fp := ssh.FingerprintSHA256(key)
		var known string
		a.store.Read(func(d *Data) {
			if k := d.known(addr); k != nil {
				known = k.Fingerprint
			}
		})
		if known == "" {
			a.store.Update(func(d *Data) error {
				if d.known(addr) == nil {
					d.KnownHosts = append(d.KnownHosts, KnownHost{Addr: addr, Type: key.Type(), Fingerprint: fp, AddedAt: time.Now().Unix()})
				}
				return nil
			})
			log.Printf("known host baru %s %s", addr, fp)
			return nil
		}
		if known != fp {
			return &hostKeyErr{addr: addr, got: fp, want: known}
		}
		return nil
	}
}

func (a *App) dialHost(ctx context.Context, id string) (*ssh.Client, error) {
	return a.dialHostDepth(ctx, id, 0)
}

func (a *App) dialHostDepth(ctx context.Context, id string, depth int) (*ssh.Client, error) {
	if depth > 3 {
		return nil, fmt.Errorf("%w: rantai jump host terlalu panjang / berputar", errFatal)
	}
	var h Host
	var ai authInfo
	var aerr error
	found := false
	a.store.Read(func(d *Data) {
		if hp := d.host(id); hp != nil {
			found, h = true, *hp
			ai, aerr = d.authFor(h)
		}
	})
	if !found {
		return nil, fmt.Errorf("%w: host tidak ditemukan", errFatal)
	}
	if aerr != nil {
		return nil, fmt.Errorf("%w: %v", errFatal, aerr)
	}
	methods, err := authMethods(ai)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errFatal, err)
	}
	addr := net.JoinHostPort(h.Address, strconv.Itoa(h.Port))
	cfg := &ssh.ClientConfig{User: ai.user, Auth: methods, Timeout: 15 * time.Second, HostKeyCallback: a.hostKeyCallback(addr)}

	var conn net.Conn
	var jump *ssh.Client
	if h.JumpHostID != "" {
		jump, err = a.dialHostDepth(ctx, h.JumpHostID, depth+1)
		if err != nil {
			return nil, fmt.Errorf("jump host: %w", err)
		}
		conn, err = jump.Dial("tcp", addr)
		if err != nil {
			jump.Close()
			return nil, fmt.Errorf("jump host tidak bisa membuka %s: %v", addr, err)
		}
	} else {
		d := net.Dialer{Timeout: 15 * time.Second, KeepAlive: 15 * time.Second}
		if conn, err = d.DialContext(ctx, "tcp", addr); err != nil {
			return nil, err
		}
		conn.SetDeadline(time.Now().Add(30 * time.Second))
	}
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		conn.Close()
		if jump != nil {
			jump.Close()
		}
		return nil, err
	}
	if jump == nil {
		conn.SetDeadline(time.Time{})
	}
	client := ssh.NewClient(c, chans, reqs)
	if jump != nil {
		go func() { client.Wait(); jump.Close() }()
	}
	return client, nil
}

// keepAlive mengirim keepalive@openssh.com; koneksi yang tak menjawab ditutup.
func keepAlive(ctx context.Context, c *ssh.Client, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			errc := make(chan error, 1)
			go func() { _, _, err := c.SendRequest("keepalive@openssh.com", true, nil); errc <- err }()
			select {
			case err := <-errc:
				if err != nil {
					c.Close()
					return
				}
			case <-time.After(15 * time.Second):
				c.Close()
				return
			case <-ctx.Done():
				return
			}
		}
	}
}

func (a *App) keepAliveEvery() time.Duration {
	n := 20
	a.store.Read(func(d *Data) { n = d.Settings.KeepAlive })
	if n < 5 {
		n = 5
	}
	return time.Duration(n) * time.Second
}

func humanErr(err error) (msg string, fatal bool) {
	var hk *hostKeyErr
	s := err.Error()
	switch {
	case errors.As(err, &hk):
		return hk.Error(), true
	case errors.Is(err, errFatal):
		return strings.ReplaceAll(s, "fatal: ", ""), true
	case strings.Contains(s, "unable to authenticate"), strings.Contains(s, "password ditolak"):
		return "Login SSH ditolak (user / password / kunci salah). Dihentikan supaya IP Anda tidak diblokir fail2ban.", true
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
