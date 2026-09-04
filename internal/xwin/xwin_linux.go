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

// Window is a full-screen override-redirect X11 window (no WM decoration, no
// resizing, always on top) that you Blit *image.RGBA into. This avoids the
// compositor tiling/resizing/clipping the QR display.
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

	// Cover one monitor — the one under the pointer. A window the size of the
	// whole multi-head area gets managed/tiled by some compositors (niri via
	// xwayland-satellite), which defeats the override-redirect. Fall back to
	// the reported screen at 0,0 (correct for a single-headed X server).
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
		xproto.CwBackPixel|xproto.CwOverrideRedirect|xproto.CwEventMask,
		[]uint32{
			screen.WhitePixel,
			1, // override-redirect: bypass the window manager
			uint32(xproto.EventMaskExposure | xproto.EventMaskKeyPress),
		})

	xproto.ChangeProperty(c, xproto.PropModeReplace, wid, xproto.AtomWmName,
		xproto.AtomString, 8, uint32(len(title)), []byte(title))
	// NOT "qr-clip": that app-id is the receiver's status window, and a niri
	// window-rule matching it would pull this override-redirect window under
	// management (tiled / resized / clipped), which is exactly what we avoid.
	class := "qr-send\x00qr-send\x00"
	xproto.ChangeProperty(c, xproto.PropModeReplace, wid, xproto.AtomWmClass,
		xproto.AtomString, 8, uint32(len(class)), []byte(class))

	gc, _ := xproto.NewGcontextId(c)
	xproto.CreateGC(c, gc, xproto.Drawable(wid), 0, nil)

	xproto.MapWindow(c, wid)
	xproto.ConfigureWindow(c, wid, xproto.ConfigWindowStackMode,
		[]uint32{uint32(xproto.StackModeAbove)})
	// grab the keyboard so q / esc work without focus
	xproto.GrabKeyboard(c, true, wid, xproto.TimeCurrentTime,
		xproto.GrabModeAsync, xproto.GrabModeAsync)

	// Round-trip again: a bad depth or an over-large window surfaces now, while
	// the terminal fallback is still on the table.
	if _, err := xproto.GetInputFocus(c).Reply(); err != nil {
		return nil, fmt.Errorf("xwin: window setup failed: %w", err)
	}

	win := &Window{
		c: c, win: wid, gc: gc, depth: screen.RootDepth,
		w: w, h: h,
		maxReq: int(setup.MaximumRequestLength) * 4,
		events: make(chan Event, 8),
		done:   make(chan struct{}),
	}
	if win.maxReq < 1<<16 {
		win.maxReq = 1 << 16
	}

	ok = true
	go win.loop()
	return win, nil
}

// Size is the fixed full-screen size.
func (w *Window) Size() (int, int) { return w.w, w.h }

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
	xproto.UngrabKeyboard(w.c, xproto.TimeCurrentTime)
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
	iw := img.Rect.Dx()
	ih := img.Rect.Dy()
	if iw > w.w {
		iw = w.w
	}
	if ih > w.h {
		ih = w.h
	}
	ox := (w.w - iw) / 2
	oy := (w.h - ih) / 2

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

	// clear then paint (so a smaller frame doesn't leave stale pixels)
	xproto.PolyFillRectangle(w.c, xproto.Drawable(w.win), w.whiteGC(),
		[]xproto.Rectangle{{X: 0, Y: 0, Width: uint16(w.w), Height: uint16(w.h)}})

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
		case xproto.KeyPressEvent:
			w.emit(Event{Kind: Key, Rune: keysym(w.c, e.Detail, e.State)})
		case xproto.DestroyNotifyEvent:
			w.emit(Event{Kind: Close})
			return
		}
	}
}

func (w *Window) emit(e Event) {
	select {
	case w.events <- e:
	case <-w.done:
	default:
	}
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
	}
	if ks >= 0x20 && ks <= 0x7e {
		return rune(ks)
	}
	return 0
}
