package main

import (
	"time"

	"qr-clip/internal/qrterm"
	"qr-clip/internal/xwin"
)

// runGUI shows the cycling QR grid in an X11 window. It returns an error if a
// window can't be opened (caller falls back to the terminal); nil when the user
// closes the window.
func runGUI(m model, scale int) error {
	win, err := xwin.Open("qr-clip — sending")
	if err != nil {
		return err
	}
	defer win.Close()

	if scale < 1 {
		scale = 1
	}

	layout := func() {
		w, h := win.Size()
		cols, rows := qrterm.GridFitPx(m.modules, scale, w-8, h-8)
		if m.fixedCols > 0 {
			cols = m.fixedCols
		}
		per := cols*rows - 1 // one cell is the stream header
		per = clampPer(per, m.maxPer, m.total)
		m.cols, m.perData = cols, per
		m.withHeaderCell = true
		if m.off >= m.total {
			m.off = 0
		}
	}
	layout()

	redraw := func() {
		texts, _, _ := m.screen()
		img, err := qrterm.GridImage(texts, m.cols, scale)
		if err != nil {
			return
		}
		win.Blit(img)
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
			if paused {
				continue
			}
			m.advance()
			redraw()
		}
	}
}
