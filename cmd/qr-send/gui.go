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
	aw, ah := W-8, H-8

	// scale: use -scale if given, else the largest at which one QR fits with
	// several per row.
	scale := m.scale
	if scale <= 0 {
		scale = 3
		for s := 12; s >= 2; s-- {
			if m.modules*s <= aw && m.modules*s <= ah {
				c, _ := qrterm.GridFitPx(m.modules, s, aw, ah)
				if c >= 3 || (m.whole != "" && c >= 1) {
					scale = s
					break
				}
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
