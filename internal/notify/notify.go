// Package notify shows one transient desktop notification, updated in place to
// report progress, then cleared shortly after the transfer ends. It can carry
// action buttons; invocations arrive on Actions(). All best-effort — a no-op
// when there is no notification service.
package notify

import "sync"

// Action is one button: Key is returned on Actions() when clicked, Label is
// what the user sees.
type Action struct{ Key, Label string }

// Progress is a handle to one notification that gets replaced in place.
type Progress struct {
	mu      sync.Mutex
	id      uint32
	closed  chan struct{}
	actions chan string
}

// New starts a progress notification. Closed() fires if the user dismisses it;
// Actions() delivers the Key of any button they click.
func New() *Progress {
	p := &Progress{closed: make(chan struct{}), actions: make(chan string, 4)}
	p.id = show(0, "qr-clip", "scanning for a QR code…", 0, nil)
	watch(p)
	return p
}

// Show updates the notification with summary/body and (re)sets its buttons. It
// stays up while the transfer runs.
func (p *Progress) Show(summary, body string, actions ...Action) {
	if p == nil {
		return
	}
	p.setID(show(p.currentID(), summary, body, 0, actions))
}

// Done posts the final line (short expiry) with optional buttons.
func (p *Progress) Done(summary, body string, actions ...Action) {
	if p == nil {
		return
	}
	p.setID(show(p.currentID(), summary, body, 8000, actions))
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

// Closed is closed when the user dismisses the toast. Nil-safe.
func (p *Progress) Closed() <-chan struct{} {
	if p == nil {
		return nil
	}
	return p.closed
}

// Actions delivers the Key of each button the user clicks. Nil-safe.
func (p *Progress) Actions() <-chan string {
	if p == nil {
		return nil
	}
	return p.actions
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

func (p *Progress) fireAction(key string) {
	select {
	case p.actions <- key:
	default:
	}
}
