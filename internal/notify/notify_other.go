//go:build !linux

package notify

// No desktop-notification backend off Linux; qr-recv falls back to its
// terminal status view there.
func show(id uint32, summary, body string, timeoutMS int32, actions []Action) uint32 { return id }
func closeID(id uint32)                                                              {}
func watch(p *Progress)                                                              {}
