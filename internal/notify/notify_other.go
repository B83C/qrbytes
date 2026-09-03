//go:build !linux

package notify

func send(summary, body string, urgent bool) {}
