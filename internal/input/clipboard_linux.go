//go:build linux

package input

import "os/exec"

func readClipboard() ([]byte, error) {
	return exec.Command("wl-paste", "--no-newline").Output()
}
