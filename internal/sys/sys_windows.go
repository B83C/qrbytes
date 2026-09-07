//go:build windows

package sys

import "github.com/atotto/clipboard"

// Copy puts data on the Windows clipboard.
func Copy(data []byte) error { return clipboard.WriteAll(string(data)) }

// Paste reads the system clipboard.
func Paste() ([]byte, error) { t, err := clipboard.ReadAll(); return []byte(t), err }
