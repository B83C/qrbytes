package notify

import "testing"

// Nil-safe and no-panic when there's no notification service (CI, non-Linux).
func TestProgressNilAndNoService(t *testing.T) {
	var p *Progress
	p.Show("a", "b")
	p.Done("a", "b", true)
	p.Close()
	if p.Closed() != nil {
		t.Fatal("nil Progress Closed() should be nil")
	}

	q := &Progress{closed: make(chan struct{})}
	q.Show("x", "y") // no bus in tests -> id stays 0, must not panic
	q.Done("x", "y", false)
	q.markClosed()
	select {
	case <-q.Closed():
	default:
		t.Fatal("markClosed did not close the channel")
	}
	q.markClosed() // idempotent
}
