//go:build windows

package singleton

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

func lockPath(name string) string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base = os.TempDir()
	}
	dir := filepath.Join(base, "qr-clip")
	os.MkdirAll(dir, 0o700)
	return filepath.Join(dir, name+".pid")
}

func takeOver(name string) func() {
	path := lockPath(name)

	if b, err := os.ReadFile(path); err == nil {
		if old, err := strconv.Atoi(trim(string(b))); err == nil && old > 0 && old != os.Getpid() {
			if alive(old) {
				exec.Command("taskkill", "/PID", strconv.Itoa(old), "/T", "/F").Run()
				for i := 0; i < 20 && alive(old); i++ {
					time.Sleep(50 * time.Millisecond)
				}
			}
		}
	}

	os.WriteFile(path, []byte(strconv.Itoa(os.Getpid())), 0o600)
	return func() {
		if b, err := os.ReadFile(path); err == nil && trim(string(b)) == strconv.Itoa(os.Getpid()) {
			os.Remove(path)
		}
	}
}

func alive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	// on Windows FindProcess opens a handle; Signal(0) is unsupported, so probe
	// via tasklist
	out, err := exec.Command("tasklist", "/FI", "PID eq "+strconv.Itoa(pid), "/NH").Output()
	_ = p
	return err == nil && len(trim(string(out))) > 0 && !contains(string(out), "No tasks")
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func trim(s string) string {
	i, j := 0, len(s)
	for i < j && (s[i] == ' ' || s[i] == '\n' || s[i] == '\r' || s[i] == '\t') {
		i++
	}
	for j > i && (s[j-1] == ' ' || s[j-1] == '\n' || s[j-1] == '\r' || s[j-1] == '\t') {
		j--
	}
	return s[i:j]
}
