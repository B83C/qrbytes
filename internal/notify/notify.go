// Package notify shows transient desktop notifications — a single one that is
// updated in place to report progress, then closed shortly after the transfer
// ends. All best-effort: a no-op when there is no notification service.
package notify

// Progress is a handle to one notification that gets replaced in place.
type Progress struct{ id uint32 }

// Show updates the notification with summary/body (creating it on first call).
// It stays up while the transfer runs (0 = no expiry); the caller refreshes it
// as progress changes and replaces it with Done at the end.
func (p *Progress) Show(summary, body string) { p.id = show(p.id, summary, body, false, 0) }

// Done posts the final line with a short expiry so it clears on its own.
// ok=false marks a failure (same short lifetime — no sticky toast).
func (p *Progress) Done(summary, body string, ok bool) {
	p.id = show(p.id, summary, body, false, 6000)
}

// Close dismisses the notification immediately (e.g. nothing was ever received).
func (p *Progress) Close() {
	if p.id != 0 {
		closeID(p.id)
		p.id = 0
	}
}
