package main

import (
	"time"

	"qr-clip/internal/qrterm"
	"qr-clip/internal/xwin"
)

// runGUI shows the cycling QR grid in an X11 window, as densely as it can — if
// the whole payload fits one screen it shows it static (the receiver gets
// everything in a single screenshot). Returns an error if no window opens.
func runGUI(m model) error {
	win, err := xwin.Open("qr-clip — sending")
	if err != nil {
		return err
	}
	defer win.Close()

	// total cells to place: 1 for a whole-payload QR, else header + all chunks.
	wantAll := 1
	if m.whole == "" {
		wantAll = m.total + 1
	}

	// pickScale: given the window, the largest scale in [2,10] at which all
	// cells fit; falls back to 3 (and the caller cycles) if none do.
	pickScale := func() (scale, cols, rows int, all bool) {
		w, h := win.Size()
		aw, ah := w-8, h-8
		if m.scale > 0 {
			c, r := qrterm.GridFitPx(m.modules, m.scale, aw, ah)
			return m.scale, c, r, c*r >= wantAll
		}
		for s := 10; s >= 2; s-- {
			c, r := qrterm.GridFitPx(m.modules, s, aw, ah)
			if c*r >= wantAll {
				return s, c, r, true
			}
		}
		c, r := qrterm.GridFitPx(m.modules, 3, aw, ah)
		return 3, c, r, false
	}

	scale := 3
	static := false

	layout := func() {
		s, cols, rows, all := pickScale()
		scale = s
		static = all
		if m.fixedCols > 0 {
			cols = m.fixedCols
		}
		m.withHeaderCell = m.whole == ""
		if m.whole != "" {
			m.cols, m.perData = 1, 0
			return
		}
		if all {
			m.cols, m.perData = cols, m.total // show every chunk at once
			m.off = 0
			return
		}
		per := cols*rows - 1
		m.cols, m.perData = cols, clampPer(per, m.maxPer, m.total)
		if m.off >= m.total {
			m.off = 0
		}
	}
	layout()

	redraw := func() {
		texts, _, _ := m.screen()
		if img, err := qrterm.GridImage(texts, m.cols, scale); err == nil {
			win.Blit(img)
		}
	}
	redraw()

	tick := time.NewTicker(m.delay)
	defer tick.Stop()
	paused := false

	for {
		select {
		case e := <-win.Events():
			switch e.Kind {
			case xwin.Close:
				return nil
			case xwin.Resize:
				layout()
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
			m.advance()
			redraw()
		}
	}
}
