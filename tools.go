package main

// Alat tambahan: dasbor kesehatan server, perintah ke banyak server, "Buka di SQLyog",
// cadangan terenkripsi, dan impor host dari ~/.ssh/config, PuTTY, SQLyog.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/scrypt"
	"golang.org/x/crypto/ssh"
	"golang.org/x/sys/windows/registry"
)

// ---------------------------------------------------------------- eksekusi perintah

type execResult struct {
	HostID string `json:"hostId"`
	Output string `json:"output"`
	Code   int    `json:"code"`
	Error  string `json:"error"`
	Ms     int64  `json:"ms"`
	Cut    bool   `json:"cut"`
}

// capBuf menampung keluaran stdout+stderr bersama, dibatasi max byte.
// Sengaja TIDAK menyematkan bytes.Buffer: io.Copy akan memakai Buffer.ReadFrom dari dua goroutine
// sekaligus (tanpa kunci) dan keluaran hilang secara acak.
type capBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
	cut bool
}

func (b *capBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if room := b.max - b.buf.Len(); room < len(p) {
		b.cut = true
		if room > 0 {
			b.buf.Write(p[:room])
		}
		return len(p), nil
	}
	return b.buf.Write(p)
}

func (b *capBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// execOn menjalankan satu perintah non-interaktif dan mengembalikan keluaran + kode keluar.
func (a *App) execOn(hostID, cmd string, timeout time.Duration) execResult {
	start := time.Now()
	res := execResult{HostID: hostID, Code: -1}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	c, err := a.dialHost(ctx, hostID)
	if err != nil {
		res.Error, _ = humanErr(err)
		res.Ms = time.Since(start).Milliseconds()
		return res
	}
	defer c.Close()
	s, err := c.NewSession()
	if err != nil {
		res.Error = "server menolak sesi: " + err.Error()
		return res
	}
	defer s.Close()
	out := &capBuf{max: 512 << 10}
	s.Stdout, s.Stderr = out, out
	done := make(chan error, 1)
	go func() { done <- s.Run(cmd) }()
	select {
	case err = <-done:
	case <-ctx.Done():
		err = fmt.Errorf("batas waktu %s habis", timeout)
		c.Close()
	}
	out.mu.Lock()
	cut := out.cut
	out.mu.Unlock()
	res.Output, res.Cut, res.Ms = out.String(), cut, time.Since(start).Milliseconds()
	var ee *ssh.ExitError
	switch {
	case err == nil:
		res.Code = 0
	case errors.As(err, &ee):
		res.Code = ee.ExitStatus()
	default:
		res.Error = err.Error()
	}
	return res
}

// ---------------------------------------------------------------- dasbor kesehatan

const statsScript = `export LC_ALL=C
echo "host=$(hostname)"
echo "os=$( . /etc/os-release 2>/dev/null; echo "$PRETTY_NAME")"
echo "kernel=$(uname -r)"
echo "uptime=$(cut -d. -f1 /proc/uptime)"
echo "load=$(cut -d' ' -f1-3 /proc/loadavg)"
echo "cpus=$(nproc 2>/dev/null || echo 1)"
awk '/^MemTotal/{t=$2}/^MemAvailable/{a=$2}/^SwapTotal/{st=$2}/^SwapFree/{sf=$2}END{print "mem="t*1024" "(t-a)*1024; print "swap="st*1024" "(st-sf)*1024}' /proc/meminfo
df -PB1 / | awk 'NR==2{print "disk="$2" "$3}'
a=$(head -1 /proc/stat); sleep 1; b=$(head -1 /proc/stat); echo "cpu=$a|$b"
[ -x /usr/lib/update-notifier/apt-check ] && echo "upd=$(timeout 20 /usr/lib/update-notifier/apt-check 2>&1)"
[ -f /var/run/reboot-required ] && echo "reboot=1"
command -v docker >/dev/null 2>&1 && echo "docker=$(docker ps -q 2>/dev/null | wc -l) $(docker ps -aq 2>/dev/null | wc -l)"
command -v systemctl >/dev/null 2>&1 && echo "failed=$(systemctl --failed --no-legend --plain 2>/dev/null | awk '{print $1}' | head -5 | tr '\n' ' ')"
true`

type serverStats struct {
	HostID   string   `json:"hostId"`
	Error    string   `json:"error"`
	Host     string   `json:"host"`
	OS       string   `json:"os"`
	Kernel   string   `json:"kernel"`
	Uptime   int64    `json:"uptime"`
	Load     string   `json:"load"`
	CPUs     int      `json:"cpus"`
	CPU      float64  `json:"cpu"`
	MemTotal int64    `json:"memTotal"`
	MemUsed  int64    `json:"memUsed"`
	SwapTot  int64    `json:"swapTotal"`
	SwapUsed int64    `json:"swapUsed"`
	DiskTot  int64    `json:"diskTotal"`
	DiskUsed int64    `json:"diskUsed"`
	Updates  int      `json:"updates"`
	Security int      `json:"security"`
	Reboot   bool     `json:"reboot"`
	Docker   []int    `json:"docker"`
	Failed   []string `json:"failed"`
	Ms       int64    `json:"ms"`
}

func two(s string) (int64, int64) {
	f := strings.Fields(s)
	if len(f) < 2 {
		return 0, 0
	}
	x, _ := strconv.ParseInt(f[0], 10, 64)
	y, _ := strconv.ParseInt(f[1], 10, 64)
	return x, y
}

func cpuPercent(s string) float64 {
	parts := strings.SplitN(s, "|", 2)
	if len(parts) != 2 {
		return -1
	}
	sum := func(l string) (total, idle float64) {
		for i, f := range strings.Fields(l)[1:] {
			v, _ := strconv.ParseFloat(f, 64)
			total += v
			if i == 3 || i == 4 { // idle + iowait
				idle += v
			}
		}
		return
	}
	t1, i1 := sum(parts[0])
	t2, i2 := sum(parts[1])
	if t2 <= t1 {
		return 0
	}
	return 100 * (1 - (i2-i1)/(t2-t1))
}

func (a *App) stats(hostID string) serverStats {
	r := a.execOn(hostID, statsScript, 45*time.Second)
	st := serverStats{HostID: hostID, Ms: r.Ms}
	if r.Error != "" {
		st.Error = r.Error
		return st
	}
	if r.Code != 0 && !strings.Contains(r.Output, "host=") {
		st.Error = strings.TrimSpace(r.Output)
		if st.Error == "" {
			st.Error = fmt.Sprintf("perintah gagal (kode %d)", r.Code)
		}
		if strings.Contains(st.Error, "nologin") || strings.Contains(st.Error, "not available") {
			st.Error = "akun ini khusus tunnel (tidak boleh menjalankan perintah)"
		}
		return st
	}
	for _, line := range strings.Split(r.Output, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch k {
		case "host":
			st.Host = v
		case "os":
			st.OS = v
		case "kernel":
			st.Kernel = v
		case "uptime":
			st.Uptime, _ = strconv.ParseInt(v, 10, 64)
		case "load":
			st.Load = v
		case "cpus":
			st.CPUs, _ = strconv.Atoi(v)
		case "mem":
			st.MemTotal, st.MemUsed = two(v)
		case "swap":
			st.SwapTot, st.SwapUsed = two(v)
		case "disk":
			st.DiskTot, st.DiskUsed = two(v)
		case "cpu":
			st.CPU = cpuPercent(v)
		case "upd":
			a, b, _ := strings.Cut(v, ";")
			st.Updates, _ = strconv.Atoi(strings.TrimSpace(a))
			st.Security, _ = strconv.Atoi(strings.TrimSpace(b))
		case "reboot":
			st.Reboot = true
		case "docker":
			x, y := two(v)
			st.Docker = []int{int(x), int(y)}
		case "failed":
			st.Failed = strings.Fields(v)
		}
	}
	return st
}

// ---------------------------------------------------------------- SQLyog

var sqlyogTemplate = []string{
	"Name=%NAME%", "Host=127.0.0.1", "User=%USER%", "StorePassword=0", "Password=", "Port=%PORT%", "Database=",
	"compressedprotocol=1", "readonly=0", "defaulttimeout=1", "waittimeoutvalue=28800", "Tunnel=0",
	"Http=http://www.yourdomain.com/SQLyogTunnel.php", "HTTPTime=30", "HTTPuds=0", "HTTPudsPath=", "Is401=0",
	"IsProxy=0", "Proxy=", "ProxyUser=", "ProxyPwd=", "ProxyPort=808", "401User=", "401Pwd=",
	"ContentType=text/xml", "HttpEncode=0", "SSH=0", "SshUser=", "SshPwd=", "SshHost=", "SshPort=22",
	"SshForHost=22", "SshPasswordRadio=1", "SshPrivateRadio=0", "SSHPrivateKeyPath=", "SshSavePassword=0",
	"SslChecked=0", "SshAuth=0", "Client_Key=", "Client_Cert=", "CA=", "Cipher=",
	"ObjectbrowserBkcolor=16777215", "ObjectbrowserFgcolor=0", "sqlmode_global=1", "sqlmode_value=",
	"init_command=", "keep_alive=0",
}

func sqlyogIni() string { return filepath.Join(os.Getenv("APPDATA"), "SQLyog", "sqlyog.ini") }

func sqlyogExe() string {
	for _, p := range []string{
		`C:\Program Files\SQLyog\SQLyog.exe`, `C:\Program Files\SQLyog Community\SQLyogCommunity.exe`,
		`C:\Program Files (x86)\SQLyog\SQLyog.exe`, `C:\Program Files (x86)\SQLyog Community\SQLyogCommunity.exe`,
	} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func hiddenCmd(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	return c
}

func sqlyogRunning() bool {
	out, _ := hiddenCmd("tasklist", "/FO", "CSV", "/NH").Output()
	s := strings.ToLower(string(out))
	return strings.Contains(s, `"sqlyog.exe"`) || strings.Contains(s, `"sqlyogcommunity.exe"`)
}

var reConnSection = regexp.MustCompile(`^\[Connection (\d+)\]\s*$`)

// sqlyogUpsert menambah/memperbarui koneksi bernama name. Mengembalikan "ada" bila sudah sama persis.
func sqlyogUpsert(name, user string, port int) (string, error) {
	path := sqlyogIni()
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	nl := "\n"
	if bytes.Contains(b, []byte("\r\n")) {
		nl = "\r\n"
	}
	lines := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	maxN, secStart, found := 0, -1, -1
	for i, l := range lines {
		if m := reConnSection.FindStringSubmatch(l); m != nil {
			n, _ := strconv.Atoi(m[1])
			maxN = max(maxN, n)
			secStart = i
			continue
		}
		if strings.HasPrefix(l, "[") {
			secStart = -1
		}
		if secStart >= 0 && l == "Name="+name {
			found = secStart
		}
	}
	if found >= 0 {
		end := len(lines)
		for i := found + 1; i < len(lines); i++ {
			if strings.HasPrefix(lines[i], "[") {
				end = i
				break
			}
		}
		same := true
		for i := found + 1; i < end; i++ {
			switch {
			case strings.HasPrefix(lines[i], "Host="):
				same = same && lines[i] == "Host=127.0.0.1"
				lines[i] = "Host=127.0.0.1"
			case strings.HasPrefix(lines[i], "Port="):
				same = same && lines[i] == "Port="+strconv.Itoa(port)
				lines[i] = "Port=" + strconv.Itoa(port)
			case strings.HasPrefix(lines[i], "SSH="):
				same = same && lines[i] == "SSH=0"
				lines[i] = "SSH=0"
			}
		}
		if same {
			return "ada", nil
		}
	} else {
		sec := []string{fmt.Sprintf("[Connection %d]", maxN+1)}
		for _, t := range sqlyogTemplate {
			t = strings.NewReplacer("%NAME%", name, "%USER%", user, "%PORT%", strconv.Itoa(port)).Replace(t)
			sec = append(sec, t)
		}
		for len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		lines = append(append(lines, sec...), "")
	}
	if len(b) > 0 {
		os.WriteFile(path+".dbtunnel-bak", b, 0o600)
	}
	os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, []byte(strings.Join(lines, nl)), 0o600); err != nil {
		return "", err
	}
	if found >= 0 {
		return "diperbarui", nil
	}
	return "ditambah", nil
}

// ---------------------------------------------------------------- cadangan terenkripsi

type backupSecrets struct {
	Hosts      map[string]string    `json:"hosts"`
	Keys       map[string][2]string `json:"keys"` // private, passphrase
	Identities map[string]string    `json:"identities"`
}

type backupPlain struct {
	Data    Data          `json:"data"`
	Secrets backupSecrets `json:"secrets"`
}

type backupFile struct {
	Format  string `json:"format"`
	V       int    `json:"v"`
	Created int64  `json:"created"`
	Salt    string `json:"salt"`
	Nonce   string `json:"nonce"`
	Data    string `json:"data"`
}

func backupKey(pass string, salt []byte) ([]byte, error) {
	return scrypt.Key([]byte(pass), salt, 1<<15, 8, 1, 32)
}

func (a *App) exportBackup(pass string) ([]byte, error) {
	var p backupPlain
	p.Secrets = backupSecrets{Hosts: map[string]string{}, Keys: map[string][2]string{}, Identities: map[string]string{}}
	a.store.Read(func(d *Data) {
		b, _ := json.Marshal(d)
		json.Unmarshal(b, &p.Data) // salinan dalam
		for _, h := range d.Hosts {
			if h.Password != "" {
				p.Secrets.Hosts[h.ID] = h.Password
			}
		}
		for _, k := range d.Keys {
			p.Secrets.Keys[k.ID] = [2]string{k.Private, k.Passphrase}
		}
		for _, i := range d.Identities {
			if i.Password != "" {
				p.Secrets.Identities[i.ID] = i.Password
			}
		}
	})
	// DPAPI terikat akun Windows ini — tak berguna di laptop lain; PIN tidak ikut.
	for i := range p.Data.Hosts {
		p.Data.Hosts[i].PasswordEnc = ""
	}
	for i := range p.Data.Keys {
		p.Data.Keys[i].PrivateEnc, p.Data.Keys[i].PassphraseEnc = "", ""
	}
	for i := range p.Data.Identities {
		p.Data.Identities[i].PasswordEnc = ""
	}
	p.Data.LockHash, p.Data.LockMinutes = "", 0
	plain, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	salt, nonce := make([]byte, 16), make([]byte, 12)
	rand.Read(salt)
	rand.Read(nonce)
	key, err := backupKey(pass, salt)
	if err != nil {
		return nil, err
	}
	blk, _ := aes.NewCipher(key)
	gcm, _ := cipher.NewGCM(blk)
	ct := gcm.Seal(nil, nonce, plain, []byte("dbtunnel-backup"))
	enc := base64.StdEncoding.EncodeToString
	return json.MarshalIndent(backupFile{"dbtunnel-backup", 1, time.Now().Unix(), enc(salt), enc(nonce), enc(ct)}, "", " ")
}

func decryptBackup(raw []byte, pass string) (*backupPlain, error) {
	var f backupFile
	if json.Unmarshal(raw, &f) != nil || f.Format != "dbtunnel-backup" {
		return nil, errors.New("bukan berkas cadangan DB Tunnel")
	}
	dec := base64.StdEncoding.DecodeString
	salt, e1 := dec(f.Salt)
	nonce, e2 := dec(f.Nonce)
	ct, e3 := dec(f.Data)
	if e1 != nil || e2 != nil || e3 != nil {
		return nil, errors.New("berkas cadangan rusak")
	}
	key, err := backupKey(pass, salt)
	if err != nil {
		return nil, err
	}
	blk, _ := aes.NewCipher(key)
	gcm, _ := cipher.NewGCM(blk)
	plain, err := gcm.Open(nil, nonce, ct, []byte("dbtunnel-backup"))
	if err != nil {
		return nil, errors.New("sandi cadangan salah (atau berkas rusak)")
	}
	var p backupPlain
	if err := json.Unmarshal(plain, &p); err != nil {
		return nil, err
	}
	for i := range p.Data.Hosts {
		p.Data.Hosts[i].Password = p.Secrets.Hosts[p.Data.Hosts[i].ID]
	}
	for i := range p.Data.Keys {
		s := p.Secrets.Keys[p.Data.Keys[i].ID]
		p.Data.Keys[i].Private, p.Data.Keys[i].Passphrase = s[0], s[1]
	}
	for i := range p.Data.Identities {
		p.Data.Identities[i].Password = p.Secrets.Identities[p.Data.Identities[i].ID]
	}
	return &p, nil
}

// importBackup: mode "merge" menambah yang belum ada (berdasar ID), "replace" mengganti semuanya.
func (a *App) importBackup(p *backupPlain, mode string) (string, error) {
	in := p.Data
	if mode == "replace" {
		b, _ := os.ReadFile(a.store.path)
		bak := a.store.path + ".bak-" + time.Now().Format("20060102-150405")
		if err := os.WriteFile(bak, b, 0o600); err != nil {
			return "", err
		}
		a.stopAllForwards()
		a.dropAllSftp()
		err := a.store.Update(func(d *Data) error {
			lock, mins := d.LockHash, d.LockMinutes
			*d = in
			d.Version, d.LockHash, d.LockMinutes = 3, lock, mins
			return nil
		})
		if err != nil {
			return "", err
		}
		a.startRemembered()
		log.Printf("cadangan dipulihkan (ganti semua), data lama di %s", bak)
		return fmt.Sprintf("Semua data diganti (%d host, %d forward). Data lama disimpan di %s", len(in.Hosts), len(in.Forwards), filepath.Base(bak)), nil
	}
	var added [5]int
	err := a.store.Update(func(d *Data) error {
		for _, x := range in.Keys {
			if d.key(x.ID) == nil {
				d.Keys, added[0] = append(d.Keys, x), added[0]+1
			}
		}
		for _, x := range in.Identities {
			if d.identity(x.ID) == nil {
				d.Identities = append(d.Identities, x)
			}
		}
		for _, x := range in.Hosts {
			if d.host(x.ID) == nil {
				d.Hosts, added[1] = append(d.Hosts, x), added[1]+1
			}
		}
		for _, x := range in.Forwards {
			if d.forward(x.ID) != nil {
				continue
			}
			for _, o := range d.Forwards {
				if o.Type != "remote" && x.Type != "remote" && o.BindPort == x.BindPort {
					x.AutoStart = false
					x.Label += " (port bentrok)"
					break
				}
			}
			d.Forwards, added[2] = append(d.Forwards, x), added[2]+1
		}
		for _, x := range in.Snippets {
			dup := false
			for _, o := range d.Snippets {
				dup = dup || o.ID == x.ID
			}
			if !dup {
				d.Snippets, added[3] = append(d.Snippets, x), added[3]+1
			}
		}
		for _, x := range in.KnownHosts {
			if d.known(x.Addr) == nil {
				d.KnownHosts, added[4] = append(d.KnownHosts, x), added[4]+1
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Ditambahkan: %d host, %d kunci, %d forward, %d snippet, %d known host.", added[1], added[0], added[2], added[3], added[4]), nil
}

// ---------------------------------------------------------------- impor host

type importItem struct {
	Src     string `json:"src"`
	Name    string `json:"name"`
	Address string `json:"address"`
	Port    int    `json:"port"`
	User    string `json:"user"`
	KeyPath string `json:"keyPath"`
	Exists  bool   `json:"exists"`
}

func homeDir() string { h, _ := os.UserHomeDir(); return h }

func scanSSHConfig() []importItem {
	f, err := os.Open(filepath.Join(homeDir(), ".ssh", "config"))
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []importItem
	var cur []*importItem
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, _ := strings.Cut(strings.ReplaceAll(line, "=", " "), " ")
		v = strings.Trim(strings.TrimSpace(v), `"`)
		switch strings.ToLower(k) {
		case "host":
			cur = nil
			for _, pat := range strings.Fields(v) {
				if strings.ContainsAny(pat, "*?!") {
					continue
				}
				out = append(out, importItem{Src: "~/.ssh/config", Name: pat, Address: pat, Port: 22})
				cur = append(cur, &out[len(out)-1])
			}
		case "match":
			cur = nil
		}
		for _, it := range cur {
			switch strings.ToLower(k) {
			case "hostname":
				it.Address = v
			case "port":
				it.Port, _ = strconv.Atoi(v)
			case "user":
				it.User = v
			case "identityfile":
				if strings.HasPrefix(v, "~") {
					v = filepath.Join(homeDir(), v[1:])
				}
				it.KeyPath = filepath.FromSlash(v)
			}
		}
	}
	return out
}

func scanPutty() []importItem {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\SimonTatham\PuTTY\Sessions`, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer k.Close()
	names, _ := k.ReadSubKeyNames(-1)
	var out []importItem
	for _, n := range names {
		s, err := registry.OpenKey(k, n, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		host, _, _ := s.GetStringValue("HostName")
		proto, _, _ := s.GetStringValue("Protocol")
		port, _, _ := s.GetIntegerValue("PortNumber")
		user, _, _ := s.GetStringValue("UserName")
		s.Close()
		if host == "" || (proto != "" && proto != "ssh") {
			continue
		}
		if u, h, ok := strings.Cut(host, "@"); ok {
			user, host = u, h
		}
		name, _ := url.PathUnescape(n)
		out = append(out, importItem{Src: "PuTTY", Name: name, Address: host, Port: int(max(port, 1)), User: user})
	}
	return out
}

func scanSQLyog() []importItem {
	b, err := os.ReadFile(sqlyogIni())
	if err != nil {
		return nil
	}
	var out []importItem
	var cur map[string]string
	flush := func() {
		if cur != nil && cur["SSH"] == "1" && cur["SshHost"] != "" {
			p, _ := strconv.Atoi(cur["SshPort"])
			out = append(out, importItem{Src: "SQLyog", Name: cur["Name"], Address: cur["SshHost"], Port: max(p, 1), User: cur["SshUser"], KeyPath: cur["SSHPrivateKeyPath"]})
		}
	}
	for _, l := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		if reConnSection.MatchString(l) {
			flush()
			cur = map[string]string{}
			continue
		}
		if strings.HasPrefix(l, "[") {
			flush()
			cur = nil
			continue
		}
		if cur != nil {
			if k, v, ok := strings.Cut(l, "="); ok {
				cur[k] = v
			}
		}
	}
	flush()
	return out
}

// ---------------------------------------------------------------- rekam sesi terminal

// ansiStrip membuang kode warna/kursor agar log terminal enak dibaca; aman untuk potongan yang terbelah.
type ansiStrip struct {
	mu    sync.Mutex // stdout & stderr SSH menulis dari goroutine berbeda
	w     io.Writer
	state int // 0 teks, 1 ESC, 2 CSI, 3 OSC, 4 OSC-ESC
}

func (s *ansiStrip) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]byte, 0, len(p))
	for _, c := range p {
		switch s.state {
		case 0:
			switch {
			case c == 0x1b:
				s.state = 1
			case c == '\r', c == 0x07, c == 0x08, c == 0x0e, c == 0x0f:
			default:
				out = append(out, c)
			}
		case 1:
			switch c {
			case '[':
				s.state = 2
			case ']', 'P', '_', '^':
				s.state = 3
			default:
				s.state = 0
			}
		case 2:
			if c >= 0x40 && c <= 0x7e {
				s.state = 0
			}
		case 3:
			if c == 0x07 {
				s.state = 0
			} else if c == 0x1b {
				s.state = 4
			}
		case 4:
			s.state = 0
		}
	}
	s.w.Write(out) // gagal menulis log tidak boleh memutus terminal
	return len(p), nil
}

func (a *App) sessionLogDir() string {
	var dir string
	a.store.Read(func(d *Data) { dir = d.Settings.SessionLogDir })
	if dir == "" {
		dir = filepath.Join(homeDir(), "Documents", "DbTunnel-sesi")
	}
	return dir
}

var reFileSafe = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// openSessionLog membuka berkas log bila perekaman aktif (nil bila tidak).
func (a *App) openSessionLog(hostID string) (*os.File, string) {
	var on bool
	var name, addr string
	a.store.Read(func(d *Data) {
		on = d.Settings.SessionLog
		if h := d.host(hostID); h != nil {
			name, addr = h.Name, fmt.Sprintf("%s@%s:%d", h.User, h.Address, h.Port)
		}
	})
	if !on {
		return nil, ""
	}
	dir := filepath.Join(a.sessionLogDir(), reFileSafe.ReplaceAllString(name, "_"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		log.Printf("log sesi: %v", err)
		return nil, ""
	}
	p := filepath.Join(dir, time.Now().Format("2006-01-02_150405")+".log")
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		log.Printf("log sesi: %v", err)
		return nil, ""
	}
	fmt.Fprintf(f, "# DB Tunnel — sesi %s (%s) dimulai %s\n\n", name, addr, time.Now().Format("2006-01-02 15:04:05"))
	return f, p
}

// ---------------------------------------------------------------- rute

func (a *App) toolRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/stats", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ HostID string }
		decodeJSON(r, &in)
		ok(w, "stats", a.stats(in.HostID))
	})

	mux.HandleFunc("POST /api/exec", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			HostIDs []string
			Command string
			Timeout int
		}
		if err := decodeJSON(r, &in); err != nil || strings.TrimSpace(in.Command) == "" || len(in.HostIDs) == 0 {
			fail(w, 422, "pilih server & tulis perintahnya")
			return
		}
		to := time.Duration(max(5, min(in.Timeout, 900))) * time.Second
		if in.Timeout == 0 {
			to = 120 * time.Second
		}
		res := make([]execResult, len(in.HostIDs))
		var wg sync.WaitGroup
		for i, id := range in.HostIDs {
			wg.Add(1)
			go func() { defer wg.Done(); res[i] = a.execOn(id, in.Command, to) }()
		}
		wg.Wait()
		cmd := in.Command
		if len(cmd) > 120 {
			cmd = cmd[:120] + "…"
		}
		log.Printf("multi-eksekusi di %d server: %s", len(in.HostIDs), cmd)
		ok(w, "results", res)
	})

	mux.HandleFunc("POST /api/sqlyog/open", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ ForwardID string }
		decodeJSON(r, &in)
		var f Forward
		found := false
		a.store.Read(func(d *Data) {
			if p := d.forward(in.ForwardID); p != nil {
				f, found = *p, true
			}
		})
		if !found || f.Type != "local" {
			fail(w, 404, "forward lokal tidak ditemukan")
			return
		}
		exe := sqlyogExe()
		if exe == "" {
			fail(w, 404, "SQLyog tidak ditemukan di Program Files")
			return
		}
		name := "DBT - " + f.Label
		user := strings.TrimSpace(f.Note)
		if user == "" || strings.ContainsAny(user, " \t") {
			user = "root"
		}
		running := sqlyogRunning()
		var res string
		if running {
			// SQLyog menulis ulang ini saat ditutup → jangan sentuh berkasnya selagi jalan.
			b, _ := os.ReadFile(sqlyogIni())
			if !bytes.Contains(b, []byte("Name="+name)) {
				fail(w, 409, "Tutup SQLyog dulu, lalu klik lagi — koneksi baru hanya bisa ditambahkan saat SQLyog tertutup.")
				return
			}
			res = "ada"
		} else {
			var err error
			if res, err = sqlyogUpsert(name, user, f.BindPort); err != nil {
				fail(w, 500, "gagal menulis sqlyog.ini: "+err.Error())
				return
			}
			if headless() {
				// pengujian: jangan membuka jendela SQLyog
			} else if err := exec.Command(exe).Start(); err != nil {
				fail(w, 500, "gagal membuka SQLyog: "+err.Error())
				return
			}
		}
		if !a.forwardRunning(f.ID) {
			if err := a.startForward(f.ID); err == nil {
				a.rememberActive(f.ID, true)
			}
		}
		log.Printf("SQLyog: koneksi %q %s", name, res)
		ok(w, "name", name, "result", res, "running", running)
	})

	mux.HandleFunc("POST /api/backup/export", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Password string }
		decodeJSON(r, &in)
		if len(in.Password) < 8 {
			fail(w, 422, "sandi cadangan minimal 8 karakter")
			return
		}
		b, err := a.exportBackup(in.Password)
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		dir := filepath.Join(homeDir(), "Downloads")
		os.MkdirAll(dir, 0o700)
		p := filepath.Join(dir, "DbTunnel-cadangan-"+time.Now().Format("20060102-1504")+".dbtbak")
		if err := os.WriteFile(p, b, 0o600); err != nil {
			fail(w, 500, err.Error())
			return
		}
		if !headless() {
			hiddenCmd("explorer.exe", "/select,", p).Start()
		}
		log.Printf("cadangan dibuat: %s", p)
		ok(w, "path", p)
	})

	mux.HandleFunc("POST /api/backup/import", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			fail(w, 400, "berkas terlalu besar / tidak valid")
			return
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			fail(w, 400, "pilih berkas cadangan")
			return
		}
		raw, _ := io.ReadAll(f)
		f.Close()
		p, err := decryptBackup(raw, r.FormValue("password"))
		if err != nil {
			time.Sleep(500 * time.Millisecond)
			fail(w, 422, err.Error())
			return
		}
		msg, err := a.importBackup(p, r.FormValue("mode"))
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		ok(w, "message", msg)
	})

	mux.HandleFunc("GET /api/import/scan", func(w http.ResponseWriter, r *http.Request) {
		items := append(append(scanSSHConfig(), scanPutty()...), scanSQLyog()...)
		a.store.Read(func(d *Data) {
			for i := range items {
				it := &items[i]
				if it.Port == 0 {
					it.Port = 22
				}
				for _, h := range d.Hosts {
					if strings.EqualFold(h.Address, it.Address) && h.Port == it.Port && (it.User == "" || h.User == it.User) {
						it.Exists = true
					}
				}
			}
		})
		if items == nil {
			items = []importItem{}
		}
		ok(w, "items", items)
	})

	mux.HandleFunc("POST /api/import/hosts", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Items []importItem }
		if err := decodeJSON(r, &in); err != nil {
			fail(w, 400, "data tidak valid")
			return
		}
		n, keyNote := 0, []string{}
		for _, it := range in.Items {
			if it.Address == "" || !validPort(it.Port) {
				continue
			}
			keyID := ""
			if it.KeyPath != "" {
				if b, err := os.ReadFile(it.KeyPath); err == nil {
					if id, err := a.addKeyDedup(filepath.Base(it.KeyPath), string(b)); err == nil {
						keyID = id
					} else {
						keyNote = append(keyNote, filepath.Base(it.KeyPath)+": "+err.Error())
					}
				}
			}
			user := it.User
			if user == "" {
				user = "root"
			}
			err := a.store.Update(func(d *Data) error {
				d.Hosts = append(d.Hosts, Host{ID: randomHex(8), Name: it.Name, Group: "Impor " + it.Src, Address: it.Address, Port: it.Port, User: user, KeyID: keyID, Color: "sky"})
				return nil
			})
			if err == nil {
				n++
			}
		}
		ok(w, "count", n, "keyNotes", keyNote)
	})

	mux.HandleFunc("POST /api/open-folder", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Which string }
		decodeJSON(r, &in)
		dir := configDir()
		if in.Which == "sessions" {
			dir = a.sessionLogDir()
		}
		os.MkdirAll(dir, 0o700)
		if !headless() {
			hiddenCmd("explorer.exe", dir).Start()
		}
		ok(w)
	})
}

func headless() bool { return os.Getenv("DBTUNNEL_HEADLESS") != "" }
