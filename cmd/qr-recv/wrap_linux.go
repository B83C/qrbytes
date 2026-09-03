//go:build linux

package main

import (
	"os"
	"os/exec"
	"syscall"
)

// terminals we know how to launch with a stable app-id/class of "qr-clip"
// (so a niri window-rule can float + position the status window).
var terminals = []struct {
	bin  string
	args func(self string, rest []string) []string
}{
	{"foot", func(s string, r []string) []string {
		return append([]string{"--app-id=qr-clip", s}, r...)
	}},
	{"ghostty", func(s string, r []string) []string {
		return append([]string{"--class=qr-clip", "-e", s}, r...)
	}},
	{"kitty", func(s string, r []string) []string {
		return append([]string{"--class", "qr-clip", s}, r...)
	}},
	{"wezterm", func(s string, r []string) []string {
		return append(append([]string{"start", "--class", "qr-clip", "--"}, s), r...)
	}},
	{"alacritty", func(s string, r []string) []string {
		return append([]string{"--class", "qr-clip", "-e", s}, r...)
	}},
}

// relaunchInTerminal re-execs qr-recv inside a small terminal so the status
// view is visible, when it was started without one (e.g. a niri keybind).
// It only returns (false) if no terminal could be launched.
func relaunchInTerminal() bool {
	if os.Getenv("QRCLIP_INNER") != "" || uiActive() || os.Getenv("WAYLAND_DISPLAY") == "" {
		return false
	}
	self, err := os.Executable()
	if err != nil {
		self = "qr-recv"
	}
	for _, t := range terminals {
		path, err := exec.LookPath(t.bin)
		if err != nil {
			continue
		}
		argv := append([]string{t.bin}, t.args(self, os.Args[1:])...)
		env := append(os.Environ(), "QRCLIP_INNER=1")
		_ = syscall.Exec(path, argv, env)
		return false // exec failed
	}
	return false
}
