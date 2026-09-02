// Package input resolves the text qr-send should transmit.
package input

import (
	"fmt"
	"io"
	"os"
	"os/exec"
)

// Resolve picks the payload source, first match wins:
//
//	args ["--file", path] -> file
//	args ["-"]            -> stdin
//	args [text...]        -> the args joined with spaces
//	stdin not a tty       -> stdin
//	else                  -> wl-paste
func Resolve(args []string) ([]byte, string, error) {
	switch {
	case len(args) >= 2 && args[0] == "--file":
		b, err := os.ReadFile(args[1])
		return b, "file " + args[1], err
	case len(args) == 1 && args[0] == "-":
		b, err := io.ReadAll(os.Stdin)
		return b, "stdin", err
	case len(args) > 0:
		s := args[0]
		for _, a := range args[1:] {
			s += " " + a
		}
		return []byte(s), "args", nil
	}

	if fi, _ := os.Stdin.Stat(); fi != nil && fi.Mode()&os.ModeCharDevice == 0 {
		b, err := io.ReadAll(os.Stdin)
		if err == nil && len(b) > 0 {
			return b, "stdin", nil
		}
	}

	out, err := exec.Command("wl-paste", "--no-newline").Output()
	if err != nil {
		return nil, "", fmt.Errorf("no input: stdin/args empty and wl-paste failed: %w", err)
	}
	return out, "clipboard", nil
}
