//go:build !linux && !windows

package sys

import "github.com/atotto/clipboard"

// Copy puts data on the system clipboard.
func Copy(data []byte) error { return clipboard.WriteAll(string(data)) }
