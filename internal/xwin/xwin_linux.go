//go:build linux

package xwin

import (
	"errors"
	"fmt"
	"image"
	"io"
	"log"
	"sync"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/randr"
	"github.com/jezek/xgb/xproto"
)

func init() {
	// xgb logs "Could not get authority info: EOF / Trying connection without
	// authority info" to stderr on every connect where ~/.Xauthority has no
	// matching entry (normal on a rootless Xwayland). Silence it — a real auth
	// failure still surfaces as an error from NewConn.
	xgb.Logger = log.New(io.Discard, "", 0)
}

// Window is a fullscreen X11 window (via _NET_WM_STATE_FULLSCREEN) that you
// Blit *image.RGBA into.
//
// It is a normal managed window, not override-redirect: override-redirect made
// some window managers treat it like a popup menu and dismiss it on focus-out
// or an outside click, and made others (niri via xwayland-satellite) tile it.
// A managed fullscreen window keeps focus, so `q` / `esc` work, and every WM
// knows how to make it cover the screen.
type Window struct {
	c      *xgb.Conn
	win    xproto.Window
	gc     xproto.Gcontext
	wgc    xproto.Gcontext
	depth  byte
	w, h   int
	maxReq int
	events chan Event
	done   chan struct{}

	wmProtocols xproto.Atom
	wmDelete    xproto.Atom

	mu      sync.Mutex
	last    *image.RGBA // most recent frame, for cheap Expose repaints
	loopErr error
}

// Open creates a full-screen borderless window covering the default screen.
// It fails (rather than returning a half-working window) when DISPLAY is unset,
// unreachable, or the connection does not round-trip — the caller then falls
// back to the terminal renderer.
func Open(title string) (*Window, error) {
	c, err := xgb.NewConn()
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			c.Close()
		}
	}()

	setup := xproto.Setup(c)
	screen := setup.DefaultScreen(c)

	// Round-trip once: an `ssh -X` forward that only half-opened, or a server
	// that accepted auth then hung up, errors here instead of silently later.
	if _, err := xproto.GetInputFocus(c).Reply(); err != nil {
		return nil, fmt.Errorf("xwin: X connection not usable: %w", err)
	}

	// Pre-fullscreen geometry: the monitor under the pointer, so the WM picks
	// that screen to fullscreen onto. Fall back to the reported screen.
	ox, oy, w, h := pointerMonitor(c, screen.Root)
	if w <= 0 || h <= 0 {
		ox, oy = 0, 0
		w, h = int(screen.WidthInPixels), int(screen.HeightInPixels)
	}
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("xwin: X server reports a %dx%d screen", w, h)
	}

	wid, _ := xproto.NewWindowId(c)
	xproto.CreateWindow(c, screen.RootDepth, wid, screen.Root,
		int16(ox), int16(oy), uint16(w), uint16(h), 0,
		xproto.WindowClassInputOutput, screen.RootVisual,
		xproto.CwBackPixel|xproto.CwEventMask,
		[]uint32{
			screen.WhitePixel,
			uint32(xproto.EventMaskExposure | xproto.EventMaskKeyPress |
				xproto.EventMaskStructureNotify),
		})

	xproto.ChangeProperty(c, xproto.PropModeReplace, wid, xproto.AtomWmName,
		xproto.AtomString, 8, uint32(len(title)), []byte(title))
	class := "qr-send\x00qr-send\x00"
	xproto.ChangeProperty(c, xproto.PropModeReplace, wid, xproto.AtomWmClass,
		xproto.AtomString, 8, uint32(len(class)), []byte(class))

	// Close cleanly: ask the WM to send WM_DELETE_WINDOW instead of killing the
	// connection.
	wmProtocols := internAtom(c, "WM_PROTOCOLS")
	wmDelete := internAtom(c, "WM_DELETE_WINDOW")
	if wmProtocols != 0 && wmDelete != 0 {
		xproto.ChangeProperty(c, xproto.PropModeReplace, wid, wmProtocols,
			xproto.AtomAtom, 32, 1, atomBytes(wmDelete))
	}

	// Fullscreen: set the state property before mapping (WMs that read it at
	// map time), and send the client message after (WMs that need the request).
	netState := internAtom(c, "_NET_WM_STATE")
	netFull := internAtom(c, "_NET_WM_STATE_FULLSCREEN")
	if netState != 0 && netFull != 0 {
		xproto.ChangeProperty(c, xproto.PropModeReplace, wid, netState,
			xproto.AtomAtom, 32, 1, atomBytes(netFull))
	}

	gc, _ := xproto.NewGcontextId(c)
	xproto.CreateGC(c, gc, xproto.Drawable(wid), 0, nil)

	xproto.MapWindow(c, wid)

	if netState != 0 && netFull != 0 {
		ev := xproto.ClientMessageEvent{
			Format: 32, Window: wid, Type: netState,
			Data: xproto.ClientMessageDataUnionData32New(
				[]uint32{1 /* _NET_WM_STATE_ADD */, uint32(netFull), 0, 1, 0}),
		}
		xproto.SendEvent(c, false, screen.Root,
			uint32(xproto.EventMaskSubstructureNotify|xproto.EventMaskSubstructureRedirect),
			string(ev.Bytes()))
	}

	// Round-trip: a bad depth or an over-large window surfaces now, while the
	// terminal fallback is still on the table.
	if _, err := xproto.GetInputFocus(c).Reply(); err != nil {
		return nil, fmt.Errorf("xwin: window setup failed: %w", err)
	}

	win := &Window{
		c: c, win: wid, gc: gc, depth: screen.RootDepth,
		w: w, h: h,
		wmProtocols: wmProtocols, wmDelete: wmDelete,
		maxReq: int(setup.MaximumRequestLength) * 4,
		events: make(chan Event, 64),
		done:   make(chan struct{}),
	}
	if win.maxReq < 1<<16 {
		win.maxReq = 1 << 16
	}

	ok = true
	go win.loop()
	return win, nil
}

// Size is the current window size (the WM may adjust it when it fullscreens us).
func (w *Window) Size() (int, int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.w, w.h
}

func (w *Window) Events() <-chan Event { return w.events }

// Err reports why the event loop stopped: nil means a clean close (user quit or
// Close called), non-nil means the X connection broke and the caller should fall
// back to the terminal renderer.
func (w *Window) Err() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.loopErr
}

func (w *Window) setErr(e error) {
	w.mu.Lock()
	if w.loopErr == nil {
		w.loopErr = e
	}
	w.mu.Unlock()
}

func (w *Window) Close() {
	select {
	case <-w.done:
	default:
		close(w.done)
	}
	xproto.DestroyWindow(w.c, w.win)
	w.c.Close()
}

// Repaint re-sends the most recent frame. Use it to service Expose events
// without recomputing the image.
func (w *Window) Repaint() {
	w.mu.Lock()
	img := w.last
	w.mu.Unlock()
	if img != nil {
		w.paint(img)
	}
}

// Blit draws img centred (ZPixmap, RGBA -> BGRX) straight onto the window and
// remembers it for later Repaint calls. Areas outside img stay white.
func (w *Window) Blit(img *image.RGBA) {
	if img == nil || img.Rect.Dx() == 0 || img.Rect.Dy() == 0 {
		return
	}
	w.mu.Lock()
	w.last = img
	w.mu.Unlock()
	w.paint(img)
}

func (w *Window) paint(img *image.RGBA) {
	w.mu.Lock()
	ww, wh := w.w, w.h
	w.mu.Unlock()

	iw := img.Rect.Dx()
	ih := img.Rect.Dy()
	if iw > ww {
		iw = ww
	}
	if ih > wh {
		ih = wh
	}
	ox := (ww - iw) / 2
	oy := (wh - ih) / 2

	buf := make([]byte, iw*ih*4)
	for y := 0; y < ih; y++ {
		so := img.PixOffset(img.Rect.Min.X, img.Rect.Min.Y+y)
		do := y * iw * 4
		row := img.Pix[so : so+iw*4]
		for x := 0; x < iw; x++ {
			buf[do+x*4+0] = row[x*4+2] // B
			buf[do+x*4+1] = row[x*4+1] // G
			buf[do+x*4+2] = row[x*4+0] // R
			buf[do+x*4+3] = 0
		}
	}

	// clear only the margins (so a smaller frame leaves no stale pixels).
	// Clearing under the image would flash white, which a remote desktop can
	// capture and send mid-frame.
	xproto.PolyFillRectangle(w.c, xproto.Drawable(w.win), w.whiteGC(), []xproto.Rectangle{
		{X: 0, Y: 0, Width: uint16(ww), Height: uint16(oy)},
		{X: 0, Y: int16(oy + ih), Width: uint16(ww), Height: uint16(wh - oy - ih)},
		{X: 0, Y: int16(oy), Width: uint16(ox), Height: uint16(ih)},
		{X: int16(ox + iw), Y: int16(oy), Width: uint16(ww - ox - iw), Height: uint16(ih)},
	})

	rowBytes := iw * 4
	rowsPerReq := (w.maxReq - 28) / rowBytes
	if rowsPerReq < 1 {
		rowsPerReq = 1
	}
	for y := 0; y < ih; y += rowsPerReq {
		n := rowsPerReq
		if y+n > ih {
			n = ih - y
		}
		xproto.PutImage(w.c, xproto.ImageFormatZPixmap, xproto.Drawable(w.win), w.gc,
			uint16(iw), uint16(n), int16(ox), int16(oy+y), 0, w.depth,
			buf[y*rowBytes:(y+n)*rowBytes])
	}
}

func (w *Window) whiteGC() xproto.Gcontext {
	if w.wgc != 0 {
		return w.wgc
	}
	gc, _ := xproto.NewGcontextId(w.c)
	xproto.CreateGC(w.c, gc, xproto.Drawable(w.win),
		xproto.GcForeground, []uint32{0x00ffffff})
	w.wgc = gc
	return gc
}

func (w *Window) loop() {
	for {
		ev, err := w.c.WaitForEvent()
		select {
		case <-w.done: // our own Close(); WaitForEvent may return (nil,nil)
			return
		default:
		}
		if err != nil {
			w.setErr(fmt.Errorf("xwin: X connection error: %w", err))
			w.emit(Event{Kind: Close})
			return
		}
		if ev == nil {
			w.setErr(errors.New("xwin: X connection closed unexpectedly"))
			w.emit(Event{Kind: Close})
			return
		}
		switch e := ev.(type) {
		case xproto.ExposeEvent:
			w.emit(Event{Kind: Resize}) // ask for a repaint
		case xproto.ConfigureNotifyEvent:
			// the WM sized us to the real fullscreen area — track it so the
			// image stays centred.
			if int(e.Width) > 0 && int(e.Height) > 0 {
				w.mu.Lock()
				w.w, w.h = int(e.Width), int(e.Height)
				w.mu.Unlock()
				w.emit(Event{Kind: Resize})
			}
		case xproto.KeyPressEvent:
			w.emit(Event{Kind: Key, Rune: keysym(w.c, e.Detail, e.State)})
		case xproto.ClientMessageEvent:
			if e.Type == w.wmProtocols && len(e.Data.Data32) > 0 &&
				xproto.Atom(e.Data.Data32[0]) == w.wmDelete {
				w.emit(Event{Kind: Close})
				return
			}
		case xproto.DestroyNotifyEvent:
			w.emit(Event{Kind: Close})
			return
		}
	}
}

func (w *Window) emit(e Event) {
	if e.Kind == Resize {
		// a repaint request — fine to drop if one is already queued
		select {
		case w.events <- e:
		case <-w.done:
		default:
		}
		return
	}
	// keys and close must not be lost
	select {
	case w.events <- e:
	case <-w.done:
	}
}

// internAtom returns the atom for name, or 0 on failure.
func internAtom(c *xgb.Conn, name string) xproto.Atom {
	r, err := xproto.InternAtom(c, false, uint16(len(name)), name).Reply()
	if err != nil || r == nil {
		return 0
	}
	return r.Atom
}

// atomBytes encodes one atom as a 32-bit property value.
func atomBytes(a xproto.Atom) []byte {
	return []byte{byte(a), byte(a >> 8), byte(a >> 16), byte(a >> 24)}
}

// pointerMonitor returns the position and size of the RandR output under the
// mouse pointer. Zeros when RandR is unavailable or the pointer is outside
// every reported output.
func pointerMonitor(c *xgb.Conn, root xproto.Window) (x, y, w, h int) {
	if err := randr.Init(c); err != nil {
		return 0, 0, 0, 0
	}
	res, err := randr.GetScreenResourcesCurrent(c, root).Reply()
	if err != nil || res == nil {
		return 0, 0, 0, 0
	}
	p, err := xproto.QueryPointer(c, root).Reply()
	if err != nil || p == nil {
		return 0, 0, 0, 0
	}
	px, py := int(p.RootX), int(p.RootY)
	for _, crtc := range res.Crtcs {
		ci, err := randr.GetCrtcInfo(c, crtc, res.ConfigTimestamp).Reply()
		if err != nil || ci == nil || ci.Width == 0 || ci.Height == 0 {
			continue
		}
		cx, cy := int(ci.X), int(ci.Y)
		cw, ch := int(ci.Width), int(ci.Height)
		if px >= cx && px < cx+cw && py >= cy && py < cy+ch {
			return cx, cy, cw, ch
		}
	}
	return 0, 0, 0, 0
}

// keysym maps a keycode+state to a rune we care about.
func keysym(c *xgb.Conn, code xproto.Keycode, state uint16) rune {
	m, err := xproto.GetKeyboardMapping(c, code, 1).Reply()
	if err != nil || len(m.Keysyms) == 0 {
		return 0
	}
	ks := m.Keysyms[0]
	if state&xproto.ModMaskShift != 0 && len(m.Keysyms) > 1 && m.Keysyms[1] != 0 {
		ks = m.Keysyms[1]
	}
	switch ks {
	case 0xff1b:
		return 0x1b // esc
	case 0xff0d, 0xff8d:
		return '\n'
	case 0xff08:
		return 0x08 // backspace
	case 0xffff, 0xff9f:
		return 0x7f // delete
	}
	// Ctrl+letter -> control code (Ctrl-U = 0x15, Ctrl-W = 0x17, …)
	if state&xproto.ModMaskControl != 0 && ks >= 'a' && ks <= 'z' {
		return rune(ks & 0x1f)
	}
	if ks >= 0x20 && ks <= 0x7e {
		return rune(ks)
	}
	return 0
}
