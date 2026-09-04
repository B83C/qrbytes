//go:build linux

package xwin

import (
	"fmt"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

// Bar is a thin override-redirect strip glued to the top edge of the monitor
// under the pointer — a progress line for qr-recv. Green = chunks received,
// red = missing. No input, no decoration; it just paints and closes.
type Bar struct {
	c      *xgb.Conn
	win    xproto.Window
	gc     xproto.Gcontext
	depth  byte
	w, hpx int
}

// OpenBar creates the strip, `height` px tall. Errors like xwin.Open when there
// is no usable X connection.
func OpenBar(height int) (*Bar, error) {
	if height < 1 {
		height = 4
	}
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
	if _, err := xproto.GetInputFocus(c).Reply(); err != nil {
		return nil, fmt.Errorf("xwin: X connection not usable: %w", err)
	}

	ox, oy, w, _ := pointerMonitor(c, screen.Root)
	if w <= 0 {
		ox, oy, w = 0, 0, int(screen.WidthInPixels)
	}
	if w <= 0 {
		return nil, fmt.Errorf("xwin: X server reports width %d", w)
	}

	wid, _ := xproto.NewWindowId(c)
	xproto.CreateWindow(c, screen.RootDepth, wid, screen.Root,
		int16(ox), int16(oy), uint16(w), uint16(height), 0,
		xproto.WindowClassInputOutput, screen.RootVisual,
		xproto.CwBackPixel|xproto.CwOverrideRedirect|xproto.CwEventMask,
		[]uint32{
			0x00cc2222, // start all red
			1,          // override-redirect
			uint32(xproto.EventMaskExposure),
		})
	xproto.ChangeProperty(c, xproto.PropModeReplace, wid, xproto.AtomWmName,
		xproto.AtomString, 8, uint32(len("qr-recv")), []byte("qr-recv"))

	gc, _ := xproto.NewGcontextId(c)
	xproto.CreateGC(c, gc, xproto.Drawable(wid), 0, nil)

	xproto.MapWindow(c, wid)
	xproto.ConfigureWindow(c, wid, xproto.ConfigWindowStackMode,
		[]uint32{uint32(xproto.StackModeAbove)})

	if _, err := xproto.GetInputFocus(c).Reply(); err != nil {
		return nil, fmt.Errorf("xwin: bar setup failed: %w", err)
	}

	b := &Bar{c: c, win: wid, gc: gc, depth: screen.RootDepth, w: w, hpx: height}
	ok = true
	return b, nil
}

// Set paints the strip: [0,have/total) green, the rest red. have>total or
// total<=0 paints all green (done).
func (b *Bar) Set(have, total int) {
	green := b.w
	if total > 0 && have < total {
		green = have * b.w / total
	}
	if green > 0 {
		b.fill(0, green, 0x0033cc44)
	}
	if green < b.w {
		b.fill(green, b.w-green, 0x00cc2222)
	}
	// keep it on top even if something maps over it
	xproto.ConfigureWindow(b.c, b.win, xproto.ConfigWindowStackMode,
		[]uint32{uint32(xproto.StackModeAbove)})
	b.flush()
}

func (b *Bar) fill(x, w int, rgb uint32) {
	gc := b.gc
	xproto.ChangeGC(b.c, gc, xproto.GcForeground, []uint32{rgb})
	xproto.PolyFillRectangle(b.c, xproto.Drawable(b.win), gc,
		[]xproto.Rectangle{{X: int16(x), Y: 0, Width: uint16(w), Height: uint16(b.hpx)}})
}

func (b *Bar) flush() { xproto.GetInputFocus(b.c).Reply() } // round-trip = flush

// Close removes the strip.
func (b *Bar) Close() {
	xproto.DestroyWindow(b.c, b.win)
	b.c.Close()
}
