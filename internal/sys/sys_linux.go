//go:build linux

package sys

import (
	"bytes"
	"os/exec"
	"strconv"
)

// Copy puts data on the Wayland clipboard via wl-copy (byte-exact).
func Copy(data []byte) error {
	cmd := exec.Command("wl-copy")
	cmd.Stdin = bytes.NewReader(data)
	return cmd.Run()
}

// Notify sends a desktop notification via dms; a no-op if dms is absent.
func Notify(body, icon string, timeoutMS int) {
	if _, err := exec.LookPath("dms"); err != nil {
		return
	}
	args := []string{"notify", "qr-clip", body, "--timeout", strconv.Itoa(timeoutMS)}
	if icon != "" {
		args = append(args, "--icon", icon)
	}
	_ = exec.Command("dms", args...).Run()
}
