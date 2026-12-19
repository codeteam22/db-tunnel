package main

import (
	"encoding/base64"
	"io"
	"net/http"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// protect mengenkripsi teks dengan DPAPI: hanya bisa dibuka oleh akun Windows yang sama.
func protect(s string) (string, error) {
	if s == "" {
		return "", nil
	}
	b := []byte(s)
	in := windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return "", err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return base64.StdEncoding.EncodeToString(unsafe.Slice(out.Data, out.Size)), nil
}

func unprotect(s string) (string, error) {
	if s == "" {
		return "", nil
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b) == 0 {
		return "", err
	}
	in := windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return "", err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return string(unsafe.Slice(out.Data, out.Size)), nil
}

func showError(msg string) {
	t, _ := windows.UTF16PtrFromString(appName)
	m, _ := windows.UTF16PtrFromString(msg)
	windows.MessageBox(0, m, t, windows.MB_OK|windows.MB_ICONERROR)
}

var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	procShowWindow   = user32.NewProc("ShowWindow")
	procSetForegroud = user32.NewProc("SetForegroundWindow")
)

var procAllowSetFg = user32.NewProc("AllowSetForegroundWindow")

// showMsgName: pesan antar-proses "tampilkan jendela". Instance kedua tidak bisa memunculkan jendela
// tersembunyi milik proses lain dengan andal, jadi jendela itu diminta memunculkan dirinya sendiri.
const showMsgName = "DbTunnel.TampilkanJendela"

func showMsgID() uintptr {
	p, _ := windows.UTF16PtrFromString(showMsgName)
	id, _, _ := procRegisterWinMsg.Call(uintptr(unsafe.Pointer(p)))
	return id
}

// showRunning meminta instance yang sudah jalan memunculkan jendelanya (bila exe diklik lagi).
func showRunning(baseURL string) bool {
	procAllowSetFg.Call(^uintptr(0)) // ASFW_ANY: izinkan proses itu maju ke depan
	cl := http.Client{Timeout: 2 * time.Second}
	r, err := cl.Post(baseURL+"show", "text/plain", nil)
	if err != nil {
		return false
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return string(b) == appSig
}
