//go:build linux

package singleton

import (
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

func lockPath(name string) string {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = os.TempDir()
	}
	return filepath.Join(dir, name+".pid")
}

func takeOver(name string) func() {
	path := lockPath(name)

	if b, err := os.ReadFile(path); err == nil {
		if old, err := strconv.Atoi(string(trimSpace(b))); err == nil && old > 0 && old != os.Getpid() {
			if p, err := os.FindProcess(old); err == nil {
				if p.Signal(syscall.Signal(0)) == nil { // still alive
					p.Signal(syscall.SIGTERM)
					// give it a moment to release the screen/notification
					for i := 0; i < 20; i++ {
						if p.Signal(syscall.Signal(0)) != nil {
							break
						}
						time.Sleep(50 * time.Millisecond)
					}
				}
			}
		}
	}

	os.WriteFile(path, []byte(strconv.Itoa(os.Getpid())), 0o600)
	return func() {
		if b, err := os.ReadFile(path); err == nil &&
			string(trimSpace(b)) == strconv.Itoa(os.Getpid()) {
			os.Remove(path)
		}
	}
}

func trimSpace(b []byte) []byte {
	i, j := 0, len(b)
	for i < j && (b[i] == ' ' || b[i] == '\n' || b[i] == '\r' || b[i] == '\t') {
		i++
	}
	for j > i && (b[j-1] == ' ' || b[j-1] == '\n' || b[j-1] == '\r' || b[j-1] == '\t') {
		j--
	}
	return b[i:j]
}
