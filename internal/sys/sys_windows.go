//go:build windows

package sys

import "github.com/atotto/clipboard"

// Copy puts data on the Windows clipboard.
func Copy(data []byte) error { return clipboard.WriteAll(string(data)) }
