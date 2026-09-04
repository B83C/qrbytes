// Package singleton keeps only one qr-recv running: a new instance terminates
// the previous one and takes over. Linux-only; a no-op elsewhere.
package singleton

// TakeOver ends any running qr-recv (best effort) and records this process as
// the current one. name scopes the lock (e.g. "qr-recv"). Returns a release
// func to call on exit.
func TakeOver(name string) (release func()) { return takeOver(name) }
