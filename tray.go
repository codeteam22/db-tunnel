package main

// Ikon di system tray + jendela yang "ditutup" hanya disembunyikan, sehingga forward tetap jalan.
// Semua panggilan jendela berjalan di thread UI (wndproc); notifikasi boleh dari goroutine mana pun.

import (
	"fmt"
	"log"
	"os"
	"sort"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	shell32              = windows.NewLazySystemDLL("shell32.dll")
	kernel32             = windows.NewLazySystemDLL("kernel32.dll")
	procShellNotifyIcon  = shell32.NewProc("Shell_NotifyIconW")
	procSetWindowLongPtr = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProc   = user32.NewProc("CallWindowProcW")
	procCreatePopupMenu  = user32.NewProc("CreatePopupMenu")
	procAppendMenu       = user32.NewProc("AppendMenuW")
	procTrackPopupMenu   = user32.NewProc("TrackPopupMenu")
	procDestroyMenu      = user32.NewProc("DestroyMenu")
	procGetCursorPos     = user32.NewProc("GetCursorPos")
	procPostMessage      = user32.NewProc("PostMessageW")
	procLoadImage        = user32.NewProc("LoadImageW")
	procGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	procRegisterWinMsg   = user32.NewProc("RegisterWindowMessageW")
	procIsWindowVisible  = user32.NewProc("IsWindowVisible")
	procIsIconic         = user32.NewProc("IsIconic")
	procBringToTop       = user32.NewProc("BringWindowToTop")
	procGetModuleHandle  = kernel32.NewProc("GetModuleHandleW")
)

const (
	wmClose      = 0x0010
	wmNull       = 0x0000
	wmTray       = 0x8000 + 7 // WM_APP+7 (WM_APP sendiri dipakai go-webview2 untuk Dispatch)
	wmLButtonUp  = 0x0202
	wmLButtonDbl = 0x0203
	wmRButtonUp  = 0x0205
	nimAdd       = 0
	nimModify    = 1
	nimDelete    = 2
	nifMessage   = 0x1
	nifIcon      = 0x2
	nifTip       = 0x4
	nifInfo      = 0x10
	niifInfo     = 0x1
	niifWarning  = 0x2
	niifError    = 0x3
	mfString     = 0x0
	mfGrayed     = 0x1
	mfChecked    = 0x8
	mfSeparator  = 0x800
	tpmReturnCmd = 0x100
	tpmRightBtn  = 0x2
	swHide       = 0
	swShow       = 5
	swRestore    = 9
)

type notifyIconData struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         windows.GUID
	HBalloonIcon     uintptr
}

type tray struct {
	app       *App
	hwnd      uintptr
	icon      uintptr
	oldProc   uintptr
	taskbarCr uintptr // pesan "TaskbarCreated": Explorer restart → pasang ulang ikon
	showMsg   uintptr // pesan dari instance kedua: tampilkan jendela
	quitting  bool
	hintShown bool
	mu        sync.Mutex
	added     bool
}

func copyUTF16(dst []uint16, s string) {
	u, _ := windows.UTF16FromString(s)
	if len(u) > len(dst) {
		u = append(u[:len(dst)-1], 0)
	}
	copy(dst, u)
}

func (t *tray) nid() notifyIconData {
	n := notifyIconData{HWnd: t.hwnd, UID: 1}
	n.CbSize = uint32(unsafe.Sizeof(n))
	return n
}

func (t *tray) add() {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := t.nid()
	n.UFlags = nifMessage | nifIcon | nifTip
	n.UCallbackMessage = wmTray
	n.HIcon = t.icon
	copyUTF16(n.SzTip[:], windowTitle)
	r, _, _ := procShellNotifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(&n)))
	t.added = r != 0
}

func (t *tray) remove() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.added {
		return
	}
	n := t.nid()
	procShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&n)))
	t.added = false
}

func (t *tray) setTip(s string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.added {
		return
	}
	n := t.nid()
	n.UFlags = nifTip
	copyUTF16(n.SzTip[:], s)
	procShellNotifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&n)))
}

// balloon menampilkan notifikasi Windows (toast) dari ikon tray.
func (t *tray) balloon(title, msg string, level uint32) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.added {
		return
	}
	n := t.nid()
	n.UFlags = nifInfo
	n.DwInfoFlags = level
	copyUTF16(n.SzInfoTitle[:], title)
	copyUTF16(n.SzInfo[:], msg)
	procShellNotifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&n)))
}

func (t *tray) show() {
	if v, _, _ := procIsIconic.Call(t.hwnd); v != 0 {
		procShowWindow.Call(t.hwnd, swRestore)
	} else {
		procShowWindow.Call(t.hwnd, swShow)
	}
	procSetForegroud.Call(t.hwnd)
	procBringToTop.Call(t.hwnd)
}

func (t *tray) hide() { procShowWindow.Call(t.hwnd, swHide) }

// quit menutup aplikasi sungguhan (dari menu tray / pembaruan).
func (t *tray) quit() {
	t.quitting = true
	procPostMessage.Call(t.hwnd, wmClose, 0, 0)
}

func (t *tray) wndProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch {
	case msg == wmClose && !t.quitting && t.app.setting(func(s Settings) bool { return s.CloseToTray }):
		t.hide()
		if !t.hintShown {
			t.hintShown = true
			go t.balloon(windowTitle+" tetap berjalan", "Port forward tetap aktif. Klik ikon di tray untuk membuka lagi, klik kanan untuk menu & Keluar.", niifInfo)
		}
		return 0
	case msg == wmTray:
		switch uint32(lp) & 0xffff {
		case wmLButtonUp, wmLButtonDbl:
			t.show()
		case wmRButtonUp:
			t.menu()
		}
		return 0
	case t.taskbarCr != 0 && msg == t.taskbarCr:
		t.add()
	case t.showMsg != 0 && msg == t.showMsg:
		t.show()
		return 0
	}
	r, _, _ := procCallWindowProc.Call(t.oldProc, hwnd, msg, wp, lp)
	return r
}

func (t *tray) menu() {
	type fw struct {
		id, label string
		port      int
		on        bool
	}
	var list []fw
	var hasPin bool
	t.app.store.Read(func(d *Data) {
		hasPin = d.LockHash != ""
		for _, f := range d.Forwards {
			list = append(list, fw{f.ID, f.Label, f.BindPort, false})
		}
	})
	st := t.app.forwardStatuses()
	for i := range list {
		if s, ok := st[list[i].id]; ok && s.State != "off" {
			list[i].on = true
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].port < list[j].port })

	m, _, _ := procCreatePopupMenu.Call()
	add := func(flags, id uintptr, text string) {
		p, _ := windows.UTF16PtrFromString(text)
		procAppendMenu.Call(m, flags, id, uintptr(unsafe.Pointer(p)))
	}
	add(mfString, 1, "Buka "+windowTitle)
	add(mfSeparator, 0, "")
	if len(list) == 0 {
		add(mfString|mfGrayed, 0, "(belum ada port forward)")
	}
	for i, f := range list {
		flags := uintptr(mfString)
		if f.on {
			flags |= mfChecked
		}
		add(flags, uintptr(100+i), fmt.Sprintf("%s   :%d", f.label, f.port))
	}
	add(mfSeparator, 0, "")
	if hasPin {
		add(mfString, 2, "Kunci sekarang")
	}
	add(mfString, 3, "Keluar (matikan semua)")

	var pt struct{ X, Y int32 }
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroud.Call(t.hwnd) // wajib agar menu tertutup saat klik di luar
	cmd, _, _ := procTrackPopupMenu.Call(m, tpmReturnCmd|tpmRightBtn, uintptr(pt.X), uintptr(pt.Y), 0, t.hwnd, 0)
	procPostMessage.Call(t.hwnd, wmNull, 0, 0)
	procDestroyMenu.Call(m)

	switch {
	case cmd == 1:
		t.show()
	case cmd == 2:
		t.app.lockNow()
	case cmd == 3:
		t.quit()
	case cmd >= 100 && int(cmd-100) < len(list):
		f := list[cmd-100]
		go func() {
			if f.on {
				t.app.stopForward(f.id)
				t.app.rememberActive(f.id, false)
				return
			}
			if err := t.app.startForward(f.id); err != nil {
				t.balloon(f.label, err.Error(), niifError)
				return
			}
			t.app.rememberActive(f.id, true)
		}()
	}
}

// attachTray memasang ikon tray & mengambil alih WM_CLOSE jendela WebView2.
func (a *App) attachTray(hwnd uintptr) *tray {
	t := &tray{app: a, hwnd: hwnd}
	hinst, _, _ := procGetModuleHandle.Call(0)
	cx, _, _ := procGetSystemMetrics.Call(49) // SM_CXSMICON
	cy, _, _ := procGetSystemMetrics.Call(50)
	t.icon, _, _ = procLoadImage.Call(hinst, 1, 1 /* IMAGE_ICON */, cx, cy, 0)
	name, _ := windows.UTF16PtrFromString("TaskbarCreated")
	t.taskbarCr, _, _ = procRegisterWinMsg.Call(uintptr(unsafe.Pointer(name)))
	t.showMsg = showMsgID()
	gwlpWndProc := ^uintptr(3) // -4
	t.oldProc, _, _ = procSetWindowLongPtr.Call(hwnd, gwlpWndProc, windows.NewCallback(t.wndProc))
	t.add()
	if !t.added {
		log.Printf("ikon tray gagal dipasang")
	}
	return t
}

// ---------------------------------------------------------------- notifikasi

func (a *App) notify(title, msg string, level uint32) {
	if !a.setting(func(s Settings) bool { return s.NotifyDrop }) {
		return
	}
	if t := a.tray; t != nil {
		t.balloon(title, msg, level)
	}
}

func (a *App) setting(fn func(Settings) bool) (v bool) {
	a.store.Read(func(d *Data) { v = fn(d.Settings) })
	return
}

// ---------------------------------------------------------------- mulai bersama Windows

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func applyStartWithWindows(on bool) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !on {
		if err := k.DeleteValue(appName); err != nil && err != registry.ErrNotExist {
			return err
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return k.SetStringValue(appName, `"`+exe+`" --tray`)
}
