package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/ssh"
)

// Protokol WebSocket terminal:
//
//	klien → server : biner = ketikan; teks JSON {"type":"resize","cols":..,"rows":..}
//	server → klien : biner = keluaran terminal; teks JSON status/ready/error/exit
type wsWriter struct {
	ctx context.Context
	c   *websocket.Conn
}

func (w wsWriter) Write(p []byte) (int, error) {
	if err := w.c.Write(w.ctx, websocket.MessageBinary, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (a *App) handleTerm(w http.ResponseWriter, r *http.Request) {
	hostID := r.URL.Query().Get("host")
	cols, _ := strconv.Atoi(r.URL.Query().Get("cols"))
	rows, _ := strconv.Atoi(r.URL.Query().Get("rows"))
	if cols < 10 {
		cols = 120
	}
	if rows < 3 {
		rows = 30
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(8 << 20)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	send := func(v any) {
		b, _ := json.Marshal(v)
		c.Write(ctx, websocket.MessageText, b)
	}
	fail := func(msg string) {
		send(map[string]any{"type": "error", "msg": msg})
		c.Close(websocket.StatusNormalClosure, "")
	}

	// pesan dari klien selama menyambung: hanya pantau penutupan
	client, err := a.dialHost(ctx, hostID)
	if err != nil {
		msg, _ := humanErr(err)
		fail(msg)
		return
	}
	defer client.Close()
	go keepAlive(ctx, client, a.keepAliveEvery())

	sess, err := client.NewSession()
	if err != nil {
		fail("Server menolak membuka sesi: " + err.Error())
		return
	}
	defer sess.Close()
	modes := ssh.TerminalModes{ssh.ECHO: 1, ssh.TTY_OP_ISPEED: 14400, ssh.TTY_OP_OSPEED: 14400}
	if err := sess.RequestPty("xterm-256color", rows, cols, modes); err != nil {
		fail("Server menolak terminal (PTY): " + err.Error() + " — akun ini mungkin khusus tunnel (PermitTTY no).")
		return
	}
	sess.Setenv("LANG", "C.UTF-8")
	stdin, err := sess.StdinPipe()
	if err != nil {
		fail(err.Error())
		return
	}
	var out io.Writer = wsWriter{ctx, c}
	if lf, path := a.openSessionLog(hostID); lf != nil {
		defer func() {
			fmt.Fprintf(lf, "\n\n# sesi selesai %s\n", time.Now().Format("2006-01-02 15:04:05"))
			lf.Close()
		}()
		out = io.MultiWriter(out, &ansiStrip{w: lf})
		send(map[string]any{"type": "recording", "path": path})
	}
	sess.Stdout, sess.Stderr = out, out
	if err := sess.Shell(); err != nil {
		fail("Gagal membuka shell: " + err.Error())
		return
	}
	send(map[string]any{"type": "ready"})
	log.Printf("terminal dibuka ke host %s", hostID)

	go func() {
		defer cancel()
		for {
			typ, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			if typ == websocket.MessageBinary {
				a.touch()
				if _, err := stdin.Write(data); err != nil {
					return
				}
				continue
			}
			var m struct {
				Type       string `json:"type"`
				Cols, Rows int
			}
			if json.Unmarshal(data, &m) == nil && m.Type == "resize" && m.Cols > 0 && m.Rows > 0 {
				sess.WindowChange(m.Rows, m.Cols)
			}
		}
	}()

	done := make(chan error, 1)
	go func() { done <- sess.Wait() }()
	select {
	case err := <-done:
		code := 0
		var ee *ssh.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitStatus()
		} else if err != nil {
			code = -1
		}
		time.Sleep(50 * time.Millisecond) // biarkan sisa keluaran terkirim
		send(map[string]any{"type": "exit", "code": code})
		c.Close(websocket.StatusNormalClosure, "")
	case <-ctx.Done():
	}
}

// runOn menjalankan satu perintah non-interaktif di host (mis. memasang kunci publik).
func (a *App) runOn(hostID, cmd string) (string, error) {
	r := a.execOn(hostID, cmd, 40*time.Second)
	switch {
	case r.Error != "":
		return r.Output, errors.New(r.Error)
	case r.Code != 0:
		return r.Output, fmt.Errorf("kode keluar %d", r.Code)
	}
	return r.Output, nil
}
