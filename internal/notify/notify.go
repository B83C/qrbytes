// Package notify shows one transient desktop notification, updated in place to
// report progress, then cleared shortly after the transfer ends. All
// best-effort: a no-op when there is no notification service.
package notify

import "sync"

// Progress is a handle to one notification that gets replaced in place.
type Progress struct {
	mu     sync.Mutex
	id     uint32
	closed chan struct{} // fires once when the user dismisses the toast
}

// New starts a progress notification. Closed() fires if the user dismisses it.
func New() *Progress {
	p := &Progress{closed: make(chan struct{})}
	p.id = show(0, "qr-clip", "scanning for a QR code…", false, 0)
	watchClosed(p) // one watcher; it reads currentID() on every signal
	return p
}

// Show updates the notification (creating it if the daemon dropped it). It
// stays up while the transfer runs; the caller refreshes it as progress
// changes and replaces it with Done at the end.
func (p *Progress) Show(summary, body string) {
	if p == nil {
		return
	}
	id := show(p.currentID(), summary, body, false, 0)
	p.setID(id)
}

// Done posts the final line with a short expiry; Close then clears it.
func (p *Progress) Done(summary, body string, ok bool) {
	if p == nil {
		return
	}
	p.setID(show(p.currentID(), summary, body, false, 5000))
}

// Close dismisses the notification immediately.
func (p *Progress) Close() {
	if p == nil {
		return
	}
	if id := p.currentID(); id != 0 {
		closeID(id)
		p.setID(0)
	}
}

// Closed returns a channel closed when the user dismisses the toast (never
// fires if there is no notification service). Nil-safe.
func (p *Progress) Closed() <-chan struct{} {
	if p == nil {
		return nil
	}
	return p.closed
}

func (p *Progress) currentID() uint32 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.id
}

func (p *Progress) setID(id uint32) {
	p.mu.Lock()
	p.id = id
	p.mu.Unlock()
}

func (p *Progress) markClosed() {
	select {
	case <-p.closed:
	default:
		close(p.closed)
	}
}
