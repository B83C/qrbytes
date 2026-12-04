//go:build !windows

package main

// The hotkey setup is Windows-only; elsewhere bind qr-recv in the desktop's
// own settings (see the README).
func platformStart(setup, daemon bool) bool {
	if setup {
		fail("-setup is Windows-only; bind qr-recv to a key in your desktop settings")
	}
	return false
}
