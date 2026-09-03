//go:build !linux

package input

import "github.com/atotto/clipboard"

func readClipboard() ([]byte, error) {
	s, err := clipboard.ReadAll()
	return []byte(s), err
}
