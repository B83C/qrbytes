//go:build linux

package sys

import (
	"bytes"
	"fmt"
	"os/exec"
)

func have(bin string) bool { _, err := exec.LookPath(bin); return err == nil }

// Copy puts data on the clipboard: wl-copy, else xclip / xsel (an ssh -X box
// often has only the X11 tools).
func Copy(data []byte) error {
	feed := func(name string, args ...string) bool {
		if !have(name) {
			return false
		}
		cmd := exec.Command(name, args...)
		cmd.Stdin = bytes.NewReader(data)
		return cmd.Run() == nil
	}
	switch {
	case feed("wl-copy"):
	case feed("xclip", "-selection", "clipboard"):
	case feed("xsel", "--clipboard", "--input"):
	default:
		return fmt.Errorf("no clipboard tool (install wl-clipboard, xclip, or xsel)")
	}
	return nil
}

// Paste reads the clipboard (wl-paste, else xclip / xsel), falling back to the
// primary selection (middle-click / highlight) when the clipboard is empty.
func Paste() ([]byte, error) {
	try := func(name string, args ...string) []byte {
		if !have(name) {
			return nil
		}
		out, err := exec.Command(name, args...).Output()
		if err != nil {
			return nil
		}
		return out
	}
	sources := []func() []byte{
		func() []byte { return try("wl-paste", "--no-newline") },
		func() []byte { return try("xclip", "-selection", "clipboard", "-o") },
		func() []byte { return try("xsel", "--clipboard", "--output") },
		func() []byte { return try("wl-paste", "--primary", "--no-newline") },
		func() []byte { return try("xclip", "-selection", "primary", "-o") },
		func() []byte { return try("xsel", "--primary", "--output") },
	}
	for _, source := range sources {
		b := source()
		if len(bytes.TrimSpace(b)) > 0 {
			return b, nil
		}
	}
	if !have("wl-paste") && !have("xclip") && !have("xsel") {
		return nil, fmt.Errorf("no clipboard tool (install wl-clipboard, xclip, or xsel)")
	}
	return nil, fmt.Errorf("clipboard empty")
}
