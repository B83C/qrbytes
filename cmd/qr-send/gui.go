package main

import (
	"fmt"
	"image"
	"image/color"
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"

	"qr-clip/internal/qrterm"
	"qr-clip/internal/wire"
	"qr-clip/internal/xwin"
)

// runGUI shows the QR in a full-screen borderless window. A whole-payload code
// is shown static; a chunk grid cycles whatever doesn't fit at once. Returns an
// error only if no window opens.
func runGUI(m model) error {
	win, err := xwin.Open("qr-clip — sending")
	if err != nil {
		return err
	}
	defer win.Close()

	W, H := win.Size()
	aw, ah := W-8, H-26 // leave room for the caption strip

	// Rechunk so the whole payload fits one screen with big, area-efficient
	// codes: aim for a modest cell count, then let a decent scale fit them.
	scale := m.scale
	if m.whole == "" {
		scale = fitDense(&m, aw, ah, scale)
	} else if scale <= 0 {
		scale = 4
		for s := 14; s >= 3; s-- {
			if m.modules*s <= aw && m.modules*s <= ah {
				scale = s
				break
			}
		}
	}

	layout := func() {
		m.withHeaderCell = m.whole == ""
		if m.whole != "" {
			m.cols, m.perData = 1, 0
			return
		}
		cols, rows := qrterm.GridFitPx(m.modules, scale, aw, ah)
		if m.fixedCols > 0 {
			cols = m.fixedCols
		}
		m.cols = cols
		m.perData = clampPer(cols*rows-1, m.maxPer, m.total)
		if m.off >= m.total {
			m.off = 0
		}
	}
	layout()

	allFit := m.whole == "" && m.perData >= m.total

	redraw := func() {
		texts, first, last := m.screen()
		cols := m.cols
		if allFit && len(texts) > 2 {
			// everything is on screen every frame; rotate the codes and nudge
			// the column count so a decoder that missed a few last grab groups
			// them differently this time
			k := m.cycle % (len(texts) - 1)
			rot := append([]string{texts[0]}, append(append([]string{}, texts[1+k:]...), texts[1:1+k]...)...)
			texts = rot
			cols += m.cycle % 3
		}
		grid, err := qrterm.GridImage(texts, cols, scale)
		if err != nil {
			return
		}
		status := fmt.Sprintf("qr-clip  %08x", m.id)
		if m.whole == "" {
			status += fmt.Sprintf("   chunks %d-%d / %d   cycle %d   %v/frame   [q]uit [space]pause [+/-]speed",
				first, last-1, m.total, m.cycle, m.delay.Round(time.Millisecond))
		} else {
			status += "   whole payload — one screenshot   [q]uit"
		}
		win.Blit(withCaption(grid, status))
	}
	redraw()

	static := m.whole != ""

	tick := time.NewTicker(m.delay)
	defer tick.Stop()
	// Xwayland may not send an Expose until the surface is on screen.
	warm := time.NewTicker(250 * time.Millisecond)
	warmEnd := time.Now().Add(3 * time.Second)
	defer warm.Stop()
	paused := false

	for {
		select {
		case <-warm.C:
			if time.Now().After(warmEnd) {
				warm.Stop()
			}
			redraw()
		case e := <-win.Events():
			switch e.Kind {
			case xwin.Close:
				return nil
			case xwin.Resize:
				redraw()
			case xwin.Key:
				switch e.Rune {
				case 'q', 'Q', 0x1b:
					return nil
				case ' ':
					paused = !paused
				case '+', '=':
					if m.delay-m.step >= m.minDelay {
						m.delay -= m.step
						tick.Reset(m.delay)
					}
				case '-', '_':
					m.delay += m.step
					tick.Reset(m.delay)
				case 'r', 'R':
					m.off, m.cycle = 0, 0
					redraw()
				}
			}
		case <-tick.C:
			if paused || static {
				continue
			}
			if allFit {
				m.cycle++ // just re-shuffle; every code is already shown
			} else {
				m.advance()
			}
			redraw()
		}
	}
}

// fitDense rechunks m so the whole payload (header + all data) sits on one
// screen using as few, and as large, QR codes as fit. Returns the module scale.
func fitDense(m *model, aw, ah, forceScale int) int {

	best := -1
	bestScale := 3
	// try scales high→low; at each, binary-search the chunk size
	scales := []int{}
	if forceScale > 0 {
		scales = []int{forceScale}
	} else {
		for s := 12; s >= 3; s-- {
			scales = append(scales, s)
		}
	}
	for _, s := range scales {
		lo, hi := 32, wire.WholeMax
		for lo < hi {
			cs := (lo + hi + 1) / 2
			m.rebuild(cs)
			cell := m.modules * s
			if cell > aw || cell > ah {
				hi = cs - 1
				continue
			}
			cols, rows := qrterm.GridFitPx(m.modules, s, aw, ah)
			if cols*rows >= m.total+1 {
				lo = cs // fits — try bigger chunks (fewer codes)
			} else {
				hi = cs - 1
			}
		}
		m.rebuild(lo)
		cols, rows := qrterm.GridFitPx(m.modules, s, aw, ah)
		if m.modules*s <= aw && m.modules*s <= ah && cols*rows >= m.total+1 {
			return s // largest scale that fits everything on one screen
		}
		if best < 0 {
			best, bestScale = lo, s
		}
	}
	// nothing fits one screen — pack as densely as we can and cycle
	m.rebuild(best)
	return bestScale
}

// withCaption returns grid with an 18px white caption strip on top.
func withCaption(grid *image.RGBA, s string) *image.RGBA {
	const strip = 18
	gw, gh := grid.Rect.Dx(), grid.Rect.Dy()
	out := image.NewRGBA(image.Rect(0, 0, gw, gh+strip))
	for i := range out.Pix {
		out.Pix[i] = 0xff
	}
	d := font.Drawer{
		Dst:  out,
		Src:  image.NewUniform(color.RGBA{0, 0, 0, 255}),
		Face: basicfont.Face7x13,
		Dot:  fixed.P(4, 13),
	}
	d.DrawString(s)
	// blit grid below the strip
	for y := 0; y < gh; y++ {
		copy(out.Pix[(y+strip)*out.Stride:(y+strip)*out.Stride+gw*4],
			grid.Pix[y*grid.Stride:y*grid.Stride+gw*4])
	}
	return out
}
