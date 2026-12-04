//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows/registry"

	"qr-clip/internal/singleton"
	"qr-clip/internal/winapi"
)

// On Windows a global hotkey needs a process holding it: `qr-recv -_hotkey`
// runs hidden (started at login from the Run key) and launches a scan in a
// new console window on each press. Double-clicking qr-recv.exe opens a small
// window to choose the hotkey.

const (
	runKey       = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValue     = "qr-clip receiver"
	defaultKey   = winapi.HOTKEYF_CTRL<<8 | winapi.HOTKEYF_ALT<<8 | 'Q' // Ctrl+Alt+Q
	daemonLock   = "qr-recv-hotkey"
	createNewCon = 0x00000010 // CREATE_NEW_CONSOLE
	detached     = 0x00000008 // DETACHED_PROCESS
)

// platformStart handles the Windows-only modes; true means main should return.
func platformStart(setup, daemon bool) bool {
	switch {
	case daemon:
		runHotkeyDaemon()
		return true
	case setup || (len(os.Args) == 1 && winapi.OwnConsole()):
		winapi.ReleaseConsole()
		runSetup()
		return true
	}
	return false
}

func stateFile(name string) string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base = os.TempDir()
	}
	dir := filepath.Join(base, "qr-clip")
	os.MkdirAll(dir, 0o700)
	return filepath.Join(dir, name)
}

// savedHotkey is the hotkey-control word: virtual key | HOTKEYF_* << 8.
func savedHotkey() (word uint32, ok bool) {
	b, err := os.ReadFile(stateFile("hotkey"))
	if err != nil {
		return defaultKey, false
	}
	n, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 16)
	if err != nil || n&0xff == 0 {
		return defaultKey, false
	}
	return uint32(n), true
}

func hotkeyName(word uint32) string {
	var parts []string
	f := word >> 8
	if f&winapi.HOTKEYF_CTRL != 0 {
		parts = append(parts, "Ctrl")
	}
	if f&winapi.HOTKEYF_ALT != 0 {
		parts = append(parts, "Alt")
	}
	if f&winapi.HOTKEYF_SHIFT != 0 {
		parts = append(parts, "Shift")
	}
	vk := word & 0xff
	key := fmt.Sprintf("key %d", vk)
	switch {
	case vk >= '0' && vk <= '9', vk >= 'A' && vk <= 'Z':
		key = string(rune(vk))
	case vk >= 0x70 && vk <= 0x87:
		key = fmt.Sprintf("F%d", vk-0x6f)
	case vk == 0xBE:
		key = "."
	case vk == 0xBC:
		key = ","
	}
	return strings.Join(append(parts, key), "+")
}

func launch(args []string, flags uint32) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// scanNow starts a receiver in its own console window, which shows progress.
func scanNow() error { return launch([]string{"-scan"}, createNewCon) }

func runHotkeyDaemon() {
	release := singleton.TakeOver(daemonLock) // replaces an older listener
	defer release()
	word, _ := savedHotkey()
	runtime.LockOSThread()
	f := word >> 8
	var mods uint32
	if f&winapi.HOTKEYF_CTRL != 0 {
		mods |= winapi.MOD_CONTROL
	}
	if f&winapi.HOTKEYF_ALT != 0 {
		mods |= winapi.MOD_ALT
	}
	if f&winapi.HOTKEYF_SHIFT != 0 {
		mods |= winapi.MOD_SHIFT
	}
	status := stateFile("hotkey.status")
	if err := winapi.RegisterHotKey(1, mods, word&0xff); err != nil {
		os.WriteFile(status, []byte(hotkeyName(word)+" is taken by another program"), 0o600)
		return
	}
	defer winapi.UnregisterHotKey(1)
	os.WriteFile(status, []byte("ok"), 0o600)
	winapi.HotkeyLoop(func(int) { scanNow() })
}

// install saves the hotkey, sets or clears autostart, and (re)starts the
// listener. It returns a line for the status label.
func install(word uint32, autostart bool) string {
	if err := os.WriteFile(stateFile("hotkey"), []byte(strconv.Itoa(int(word))), 0o600); err != nil {
		return "Could not save: " + err.Error()
	}
	exe, err := os.Executable()
	if err != nil {
		return "Could not find qr-recv.exe: " + err.Error()
	}
	if k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE); err == nil {
		if autostart {
			err = k.SetStringValue(runValue, `"`+exe+`" -_hotkey`)
		} else if e := k.DeleteValue(runValue); e != nil && e != registry.ErrNotExist {
			err = e
		}
		k.Close()
		if err != nil {
			return "Could not set autostart: " + err.Error()
		}
	}
	status := stateFile("hotkey.status")
	os.Remove(status)
	if err := launch([]string{"-_hotkey"}, detached); err != nil {
		return "Could not start the listener: " + err.Error()
	}
	for range 30 {
		time.Sleep(100 * time.Millisecond)
		if b, err := os.ReadFile(status); err == nil {
			if string(b) == "ok" {
				return hotkeyName(word) + " now scans the screen."
			}
			return string(b) + " — pick another."
		}
	}
	return "The listener did not answer."
}

func uninstall() string {
	if k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE); err == nil {
		k.DeleteValue(runValue)
		k.Close()
	}
	os.Remove(stateFile("hotkey"))
	singleton.TakeOver(daemonLock)() // ends a running listener
	return "Hotkey removed."
}

func runSetup() {
	const (
		idHotkey = 1 + iota
		idAuto
		idSave
		idScan
		idRemove
		idStatus
	)
	var hk, auto, status uintptr
	word, saved := savedHotkey()

	err := winapi.RegisterClass("qr-clip-setup", func(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
		switch msg {
		case winapi.WM_CTLCOLORSTATIC:
			return winapi.WhiteBrush()
		case winapi.WM_COMMAND:
			if wp>>16 != 0 { // only button clicks
				break
			}
			switch wp & 0xffff {
			case idSave:
				w := uint32(winapi.SendMessage(hk, winapi.HKM_GETHOTKEY, 0, 0))
				if w&0xff == 0 || w>>8 == 0 {
					winapi.SetText(status, "Press a key with Ctrl, Alt or Shift in the box first.")
					break
				}
				on := winapi.SendMessage(auto, winapi.BM_GETCHECK, 0, 0) == 1
				winapi.SetText(status, "Saving…")
				go func() { winapi.SetText(status, install(w, on)) }()
			case idScan:
				if err := scanNow(); err != nil {
					winapi.SetText(status, err.Error())
				}
			case idRemove:
				go func() { winapi.SetText(status, uninstall()) }()
			}
			return 0
		case winapi.WM_CLOSE:
			winapi.DestroyWindow(hwnd)
			return 0
		case winapi.WM_DESTROY:
			winapi.PostQuitMessage()
			return 0
		}
		return winapi.DefWindowProc(hwnd, msg, wp, lp)
	})
	if err != nil {
		fail(err.Error())
	}
	winapi.InitHotkeyControl()
	runtime.LockOSThread()

	k := int32(winapi.DPI())
	px := func(v int32) int32 { return v * k / 96 }
	mon := winapi.CursorMonitor()
	ww, wh := px(440), px(230)
	win, err := winapi.CreateWindow(0, "qr-clip-setup", "qr-clip receiver",
		winapi.WS_CAPTION|winapi.WS_SYSMENU|winapi.WS_MINIMIZEBOX|winapi.WS_VISIBLE,
		mon.Left+(mon.Right-mon.Left-ww)/2, mon.Top+(mon.Bottom-mon.Top-wh)/2, ww, wh, 0, 0)
	if err != nil {
		fail(err.Error())
	}
	font := winapi.DefaultFont()
	child := func(class, text string, style uint32, x, y, w, h int32, id uintptr) uintptr {
		c, _ := winapi.CreateWindow(0, class, text, winapi.WS_CHILD|winapi.WS_VISIBLE|style,
			px(x), px(y), px(w), px(h), win, id)
		winapi.SendMessage(c, winapi.WM_SETFONT, font, 1)
		return c
	}
	child("STATIC", "Hotkey that scans the screen for qr-clip codes:", 0, 16, 14, 400, 20, 0)
	hk = child("msctls_hotkey32", "", winapi.WS_TABSTOP, 16, 38, 250, 26, idHotkey)
	winapi.SendMessage(hk, winapi.HKM_SETHOTKEY, uintptr(word), 0)
	auto = child("BUTTON", "Start with Windows", winapi.WS_TABSTOP|winapi.BS_AUTOCHECK, 16, 74, 250, 22, idAuto)
	winapi.SendMessage(auto, winapi.BM_SETCHECK, 1, 0)
	child("BUTTON", "Save", winapi.WS_TABSTOP|winapi.BS_DEFPUSH, 16, 108, 100, 30, idSave)
	child("BUTTON", "Scan now", winapi.WS_TABSTOP, 126, 108, 100, 30, idScan)
	child("BUTTON", "Remove hotkey", winapi.WS_TABSTOP, 236, 108, 120, 30, idRemove)
	msg := "Click the box and press a key combination, then Save."
	if saved {
		msg = "Current hotkey: " + hotkeyName(word) + "."
	}
	status = child("STATIC", msg, 0, 16, 150, 400, 36, idStatus)
	winapi.SetForeground(win)
	winapi.MessageLoop(win)
}
