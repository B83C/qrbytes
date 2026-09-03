//go:build linux

package sys

import (
	"bytes"
	"os/exec"
)

// Copy puts data on the Wayland clipboard via wl-copy (byte-exact).
func Copy(data []byte) error {
	cmd := exec.Command("wl-copy")
	cmd.Stdin = bytes.NewReader(data)
	return cmd.Run()
}
