// Package xwin is a minimal X11 window for blitting images, used by qr-send to
// show a denser pixel QR grid than a terminal allows (works under Xwayland).
// Linux/X11 only; Open errors elsewhere.
package xwin

// EventKind classifies a Window event.
type EventKind int

const (
	Resize EventKind = iota
	Key
	Close
)

// Event is delivered on Window.Events().
type Event struct {
	Kind EventKind
	Rune rune // for Key: 'q', ' ', '+', '-', 'r', 0x1b (esc)
}
