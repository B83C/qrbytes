//go:build linux

package xwin

import (
	"fmt"
	"image"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

// Window is a mapped X11 window you can Blit *image.RGBA into.
type Window struct {
	c      *xgb.Conn
	win    xproto.Window
	gc     xproto.Gcontext
	depth  byte
	w, h   int
	maxReq int // bytes per PutImage
	events chan Event
	done   chan struct{}
}

// Open creates and maps a window ~80% of the screen, titled title.
func Open(title string) (*Window, error) {
	c, err := xgb.NewConn()
	if err != nil {
		return nil, err
	}
	setup := xproto.Setup(c)
	screen := setup.DefaultScreen(c)

	w := int(screen.WidthInPixels) * 82 / 100
	h := int(screen.HeightInPixels) * 82 / 100

	wid, _ := xproto.NewWindowId(c)
	xproto.CreateWindow(c, screen.RootDepth, wid, screen.Root,
		0, 0, uint16(w), uint16(h), 0,
		xproto.WindowClassInputOutput, screen.RootVisual,
		xproto.CwBackPixel|xproto.CwEventMask,
		[]uint32{
			screen.WhitePixel,
			uint32(xproto.EventMaskExposure | xproto.EventMaskKeyPress |
				xproto.EventMaskStructureNotify),
		})

	// WM_NAME + WM_CLASS
	xproto.ChangeProperty(c, xproto.PropModeReplace, wid, xproto.AtomWmName,
		xproto.AtomString, 8, uint32(len(title)), []byte(title))
	class := title + "\x00" + "qr-clip\x00"
	xproto.ChangeProperty(c, xproto.PropModeReplace, wid, xproto.AtomWmClass,
		xproto.AtomString, 8, uint32(len(class)), []byte(class))
	// ask the WM to close via WM_DELETE_WINDOW
	wmProto := intern(c, "WM_PROTOCOLS")
	wmDel := intern(c, "WM_DELETE_WINDOW")
	xproto.ChangeProperty(c, xproto.PropModeReplace, wid, wmProto, xproto.AtomAtom, 32, 1,
		atomBytes(wmDel))

	gc, _ := xproto.NewGcontextId(c)
	xproto.CreateGC(c, gc, xproto.Drawable(wid), 0, nil)

	xproto.MapWindow(c, wid)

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
	go win.loop(wmDel)
	return win, nil
}

func (w *Window) Size() (int, int) { return w.w, w.h }

func (w *Window) Events() <-chan Event { return w.events }

func (w *Window) Close() {
	select {
	case <-w.done:
	default:
		close(w.done)
	}
	w.c.Close()
}

// Blit draws img at 0,0 (ZPixmap, converting RGBA -> BGRX).
func (w *Window) Blit(img *image.RGBA) {
	iw := img.Rect.Dx()
	ih := img.Rect.Dy()
	if iw == 0 || ih == 0 {
		return
	}
	buf := make([]byte, iw*ih*4)
	for y := 0; y < ih; y++ {
		so := img.PixOffset(img.Rect.Min.X, img.Rect.Min.Y+y)
		do := y * iw * 4
		row := img.Pix[so : so+iw*4]
		for x := 0; x < iw; x++ {
			r, g, b := row[x*4], row[x*4+1], row[x*4+2]
			buf[do+x*4+0] = b
			buf[do+x*4+1] = g
			buf[do+x*4+2] = r
			buf[do+x*4+3] = 0
		}
	}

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
			uint16(iw), uint16(n), 0, int16(y), 0, w.depth,
			buf[y*rowBytes:(y+n)*rowBytes])
	}
}

func (w *Window) loop(wmDel xproto.Atom) {
	for {
		ev, err := w.c.WaitForEvent()
		if err != nil {
			w.emit(Event{Kind: Close})
			return
		}
		select {
		case <-w.done:
			return
		default:
		}
		switch e := ev.(type) {
		case xproto.ConfigureNotifyEvent:
			if int(e.Width) != w.w || int(e.Height) != w.h {
				w.w, w.h = int(e.Width), int(e.Height)
				w.emit(Event{Kind: Resize})
			}
		case xproto.ExposeEvent:
			w.emit(Event{Kind: Resize}) // triggers a redraw
		case xproto.KeyPressEvent:
			w.emit(Event{Kind: Key, Rune: keysym(w.c, e.Detail, e.State)})
		case xproto.ClientMessageEvent:
			if e.Type != 0 && len(e.Data.Data32) > 0 && xproto.Atom(e.Data.Data32[0]) == wmDel {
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
	select {
	case w.events <- e:
	case <-w.done:
	default:
	}
}

func intern(c *xgb.Conn, name string) xproto.Atom {
	r, err := xproto.InternAtom(c, false, uint16(len(name)), name).Reply()
	if err != nil {
		return 0
	}
	return r.Atom
}

func atomBytes(a xproto.Atom) []byte {
	return []byte{byte(a), byte(a >> 8), byte(a >> 16), byte(a >> 24)}
}

// keysym maps a keycode+state to a rune we care about, using the core mapping.
func keysym(c *xgb.Conn, code xproto.Keycode, state uint16) rune {
	setup := xproto.Setup(c)
	m, err := xproto.GetKeyboardMapping(c, code, 1).Reply()
	if err != nil || m.KeysymsPerKeycode == 0 || len(m.Keysyms) == 0 {
		return 0
	}
	_ = setup
	shift := state&xproto.ModMaskShift != 0
	ks := m.Keysyms[0]
	if shift && len(m.Keysyms) > 1 && m.Keysyms[1] != 0 {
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

var _ = fmt.Sprint
