package notify

import "testing"

// Nil-safe and no-panic when there's no notification service (CI, non-Linux).
func TestProgressNilAndNoService(t *testing.T) {
	var p *Progress
	p.Show("a", "b")
	p.Done("a", "b")
	p.Close()
	if p.Closed() != nil {
		t.Fatal("nil Progress Closed() should be nil")
	}

	q := &Progress{closed: make(chan struct{}), actions: make(chan string, 4)}
	q.Show("x", "y", Action{"retry", "Retry"}) // no bus -> id 0, must not panic
	q.Done("x", "y", Action{"copy", "Copy"})
	q.markClosed()
	select {
	case <-q.Closed():
	default:
		t.Fatal("markClosed did not close the channel")
	}
	q.markClosed() // idempotent

	q.fireAction("retry")
	if got := <-q.Actions(); got != "retry" {
		t.Fatalf("Actions() = %q", got)
	}
}
