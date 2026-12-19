package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// keyInfo memvalidasi kunci privat lalu mengembalikan tipe, kunci publik (authorized_keys) & sidik jari.
func keyInfo(pemData, pass string) (typ, pub, fp string, err error) {
	signer, err := ssh.ParsePrivateKey([]byte(pemData))
	var pe *ssh.PassphraseMissingError
	if errors.As(err, &pe) {
		if pass == "" {
			return "", "", "", errors.New("kunci ini memakai passphrase — isi passphrase-nya")
		}
		signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(pemData), []byte(pass))
	}
	if err != nil {
		return "", "", "", fmt.Errorf("kunci privat tidak valid: %v", err)
	}
	pk := signer.PublicKey()
	return pk.Type(), strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pk))), ssh.FingerprintSHA256(pk), nil
}

func generateKey(kind, comment string) (string, error) {
	var blk *pem.Block
	var err error
	switch kind {
	case "ed25519":
		_, priv, e := ed25519.GenerateKey(rand.Reader)
		if e != nil {
			return "", e
		}
		blk, err = ssh.MarshalPrivateKey(priv, comment)
	case "rsa":
		priv, e := rsa.GenerateKey(rand.Reader, 4096)
		if e != nil {
			return "", e
		}
		blk, err = ssh.MarshalPrivateKey(priv, comment)
	default:
		return "", errors.New("jenis kunci tidak dikenal")
	}
	if err != nil {
		return "", err
	}
	return string(pem.EncodeToMemory(blk)), nil
}

// localKeyFiles: berkas kunci privat di ~/.ssh untuk diimpor.
func localKeyFiles() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	dir := filepath.Join(home, ".ssh")
	ents, _ := os.ReadDir(dir)
	var out []string
	for _, e := range ents {
		if e.IsDir() || strings.HasSuffix(e.Name(), ".pub") {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if fi, err := e.Info(); err != nil || fi.Size() > 32<<10 {
			continue
		}
		if b, err := os.ReadFile(p); err == nil && strings.Contains(string(b), "PRIVATE KEY") {
			out = append(out, p)
		}
	}
	return out
}

var reAuthorizedKey = regexp.MustCompile(`^(ssh-ed25519|ssh-rsa|ecdsa-sha2-nistp(256|384|521)) [A-Za-z0-9+/=]+$`)

// installKeyCmd: perintah idempoten menambah kunci publik ke ~/.ssh/authorized_keys.
func installKeyCmd(pub, label string) (string, error) {
	pub = strings.TrimSpace(pub)
	if !reAuthorizedKey.MatchString(pub) {
		return "", errors.New("format kunci publik tidak dikenal")
	}
	comment := regexp.MustCompile(`[^A-Za-z0-9._@-]+`).ReplaceAllString(label, "-")
	line := pub + " " + comment
	return fmt.Sprintf(`umask 077; mkdir -p ~/.ssh && touch ~/.ssh/authorized_keys && `+
		`(grep -qF '%s' ~/.ssh/authorized_keys && echo SUDAH_ADA || (echo '%s' >> ~/.ssh/authorized_keys && echo DIPASANG))`, pub, line), nil
}

// addKeyDedup menambah kunci ke Keychain; bila sidik jarinya sudah ada, ID yang lama dipakai.
func (a *App) addKeyDedup(label, pemData string) (string, error) {
	typ, pub, fp, err := keyInfo(pemData, "")
	if err != nil {
		return "", err
	}
	id := ""
	err = a.store.Update(func(d *Data) error {
		for _, k := range d.Keys {
			if k.Fingerprint == fp {
				id = k.ID
				return nil
			}
		}
		id = randomHex(8)
		d.Keys = append(d.Keys, Key{ID: id, Label: label, Type: typ, Public: pub, Fingerprint: fp, CreatedAt: time.Now().Unix(), Private: pemData})
		return nil
	})
	return id, err
}
