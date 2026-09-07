package main

import (
	"fmt"
	"image"
	"image/color"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"

	"qr-clip/internal/qrterm"
	"qr-clip/internal/sys"
	"qr-clip/internal/wire"
	"qr-clip/internal/xwin"
)

// delWord drops the trailing run of digits/'-' plus any trailing separators,
// like readline's Ctrl-W over a "3-9,42" list.
func delWord(s string) string {
	s = strings.TrimRight(s, " ,")
	i := len(s)
	for i > 0 {
		c := s[i-1]
		if (c >= '0' && c <= '9') || c == '-' {
			i--
			continue
		}
		break
	}
	return strings.TrimRight(s[:i], " ,")
}

// sanitizeRanges pulls a seq-range list out of pasted text. If the paste
// contains "-only", takes what follows it; otherwise the whole string. Then
// keeps only digits, '-', ',' and spaces.
func sanitizeRanges(s string) string {
	if i := strings.LastIndex(s, "-only"); i >= 0 {
		s = s[i+len("-only"):]
	}
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	var b strings.Builder
	for _, r := range s {
		if (r >= '0' && r <= '9') || r == '-' || r == ',' || r == ' ' {
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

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
	// usable area: leave a margin so the QR isn't jammed against the screen
	// edge (and room for the caption strip + position jitter).
	aw, ah := W*93/100, H*90/100

	// Rechunk so the whole payload fits one screen with big, area-efficient
	// codes: aim for a modest cell count, then let a decent scale fit them.
	// With a -only selection the chunk size is fixed (the seqs are tied to it),
	// so don't rechunk — just pick a scale that fits.
	scale := m.scale
	if m.whole == "" && m.sel != nil {
		if scale <= 0 {
			scale = fitScale(m.modules, aw, ah)
			if scale > 12 {
				scale = 12
			}
		}
	} else if m.whole == "" {
		scale = fitDense(&m, aw, ah, scale)
	} else if scale <= 0 {
		// One QR: big, but not edge-to-edge — an over-large code with fat
		// modules is harder for the screenshot decoder to lock onto than a
		// crisp ~2/3-screen one. Cap the on-screen size.
		scale = fitScale(m.modules, aw*3/4, ah*3/4)
		if px := m.modules * scale; px > 900 {
			scale = 900 / m.modules
		}
		if scale < 3 {
			scale = 3
		}
	}

	// "only" editor state (declared here so redraw can show the prompt)
	editing := false
	editBuf := ""
	var flash string // transient status message
	var flashAt time.Time
	say := func(s string) { flash, flashAt = s, time.Now() }

	allFit := false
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
		m.perData = clampPer(cols*rows-1, m.maxPer, m.dataCount())
		if m.off >= m.dataCount() {
			m.off = 0
		}
		allFit = m.perData >= m.dataCount()
	}
	layout()

	redraw := func() {
		texts, first, last := m.screen()
		if allFit && len(texts) > 2 {
			// everything is on screen every frame — rotate the code order so a
			// decoder that missed a few last grab groups them differently now.
			// (Column count is fixed so the grid never overflows.)
			k := m.cycle % (len(texts) - 1)
			texts = append([]string{texts[0]},
				append(append([]string{}, texts[1+k:]...), texts[1:1+k]...)...)
		}
		grid, err := qrterm.GridImage(texts, m.cols, scale)
		if err != nil {
			return
		}
		status := fmt.Sprintf("qr-clip  %08x", m.id)
		if flash != "" && time.Since(flashAt) < 3*time.Second {
			status += "   ‹ " + flash + " ›"
		}
		switch {
		case editing:
			status += fmt.Sprintf("   only seqs: %s_   ([v]paste ^U clear ^W del-word · Enter apply · Esc cancel · empty = all)", editBuf)
		case m.whole == "":
			seqLo, seqHi := m.seqAt(first), m.seqAt(max(first, last-1))
			sub := ""
			if m.sel != nil {
				sub = fmt.Sprintf(" (resend %d)", len(m.sel))
			}
			status += fmt.Sprintf("   seq %d-%d / %d%s   cycle %d   %v/frame   chunk %d  scale %d   [Q]uit [o]nly [p]aste [space]pause [+/-]speed [ ][ ]chunk [<>]scale",
				seqLo, seqHi, m.total, sub, m.cycle, m.delay.Round(time.Millisecond), m.st.ChunkSize(), scale)
		default:
			status += "   whole payload — one screenshot   [Q]uit"
		}
		// small per-frame jitter helps gozxing pick up codes it missed
		jx, jy := (m.cycle*7)%9, (m.cycle*5)%7
		win.Blit(withCaption(grid, status, jx, jy))
	}
	redraw()

	static := m.whole != ""

	// press o to type/paste a seq range list, Enter applies it.
	applyOnly := func() {
		s := strings.TrimSpace(editBuf)
		if s == "" || s == "all" || s == "*" {
			m.sel = nil
		} else if sel, err := wire.ParseRanges(s); err == nil {
			m.sel = sel
			m.rebuild(m.st.ChunkSize()) // clamps sel to in-range seqs
		}
		m.off, m.cycle = 0, 0
		layout()
	}

	tick := time.NewTicker(m.delay)
	defer tick.Stop()
	// Xwayland (and a slow `ssh -X` forward) may not send an Expose until the
	// surface is on screen — re-flip the backing store a few times to be sure.
	warm := time.NewTicker(250 * time.Millisecond)
	warmEnd := time.Now().Add(3 * time.Second)
	defer warm.Stop()
	paused := false

	// Ctrl-C from the launching shell always closes it, even if the X keyboard
	// grab (for q / esc) was refused by the server.
	sigc := make(chan os.Signal, 1)
	signal.Notify(sigc, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigc)

	for {
		select {
		case <-sigc:
			return nil
		case <-warm.C:
			if time.Now().After(warmEnd) {
				warm.Stop()
			}
			win.Repaint()
		case e := <-win.Events():
			switch e.Kind {
			case xwin.Close:
				// nil = user quit; non-nil = the X connection died, so the
				// caller drops to the terminal renderer.
				return win.Err()
			case xwin.Resize:
				win.Repaint()
			case xwin.Key:
				if editing {
					switch e.Rune {
					case 0x1b: // cancel
						editing, editBuf = false, ""
					case '\n': // apply
						editing = false
						applyOnly()
					case 0x08, 0x7f: // backspace / delete
						if editBuf != "" {
							editBuf = editBuf[:len(editBuf)-1]
						}
					case 0x15: // Ctrl-U — clear the buffer
						editBuf = ""
					case 0x17: // Ctrl-W — delete the last token
						editBuf = delWord(editBuf)
					case 'v', 'V', 0x16: // v or Ctrl-V — paste clipboard
						if b, err := sys.Paste(); err == nil {
							editBuf += sanitizeRanges(string(b))
						}
					default:
						if (e.Rune >= '0' && e.Rune <= '9') || e.Rune == '-' || e.Rune == ',' || e.Rune == ' ' {
							editBuf += string(e.Rune)
						}
					}
					redraw()
					break
				}
				switch e.Rune {
				case 'Q', 0x1b:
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
				case 'o', 'O': // edit the "only" seq list
					if m.whole == "" {
						editing = true
						if m.sel != nil {
							editBuf = wire.FormatRanges(m.sel)
						} else {
							editBuf = ""
						}
						say("editing resend list")
						redraw()
					}
				case 'p', 'P', 0x16: // paste clipboard, apply as -only immediately
					if m.whole != "" {
						say("payload is a single QR — nothing to select")
						redraw()
						break
					}
					b, err := sys.Paste()
					if err != nil {
						say("clipboard read failed: " + err.Error())
						redraw()
						break
					}
					raw := sanitizeRanges(string(b))
					if _, perr := wire.ParseRanges(raw); perr != nil || raw == "" {
						say(fmt.Sprintf("clipboard has no seq list: %.24q", strings.TrimSpace(string(b))))
						redraw()
						break
					}
					editBuf = raw
					applyOnly()
					editBuf = ""
					if m.sel == nil {
						say(fmt.Sprintf("resending all %d", m.total))
					} else {
						say(fmt.Sprintf("resending %d: %s", len(m.sel), wire.FormatRanges(m.sel)))
					}
					redraw()
				case '[', ']': // chunk size ∓ (not while resuming a fixed selection)
					if m.whole == "" && m.sel == nil {
						cs := m.st.ChunkSize()
						if e.Rune == '[' {
							cs -= 128
						} else {
							cs += 128
						}
						if cs < 64 {
							cs = 64
						}
						if cs > wire.WholeMax {
							cs = wire.WholeMax
						}
						m.off, m.cycle = 0, 0
						if m.rebuild(cs) == nil {
							layout()
							say(fmt.Sprintf("chunk %d", m.st.ChunkSize()))
							redraw()
						}
					}
				case '<', ',': // scale down
					if scale > 2 {
						scale--
						layout()
						say(fmt.Sprintf("scale %d", scale))
						redraw()
					}
				case '>', '.': // scale up
					if m.modules*(scale+1) <= aw && m.modules*(scale+1) <= ah {
						scale++
						layout()
						say(fmt.Sprintf("scale %d", scale))
						redraw()
					}
				}
			}
		case <-tick.C:
			if paused || static || editing {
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

// fitScale is the largest px-per-module at which a modules-wide QR fits aw×ah.
func fitScale(modules, aw, ah int) int {
	if modules < 1 {
		modules = 1
	}
	s := aw / modules
	if t := ah / modules; t < s {
		s = t
	}
	if s < 1 {
		s = 1
	}
	return s
}

// fitDense rechunks m for the fewest, largest QR codes. If the whole payload
// fits one screen it does; otherwise it packs the grid with the biggest chunks
// that still leave a scannable module size and cycles — never thousands of
// tiny codes, which the receiver can't keep up with. Returns the module scale.
func fitDense(m *model, aw, ah, forceScale int) int {
	scales := []int{}
	if forceScale > 0 {
		scales = []int{forceScale}
	} else {
		// 21 modules is the smallest possible QR, so fitScale(21,…) is the
		// absolute ceiling on px/module — start there so a small payload gets a
		// screen-filling code, not a postage stamp.
		top := fitScale(21, aw, ah)
		if top > 64 {
			top = 64
		}
		for s := top; s >= 3; s-- {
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
			if cols*rows >= m.dataCount()+1 {
				lo = cs // fits — try bigger chunks (fewer codes)
			} else {
				hi = cs - 1
			}
		}
		m.rebuild(lo)
		cols, rows := qrterm.GridFitPx(m.modules, s, aw, ah)
		if m.modules*s <= aw && m.modules*s <= ah && cols*rows >= m.dataCount()+1 {
			return s // largest scale that fits everything on one screen
		}
	}

	// Doesn't fit one screen → will cycle. Choose the chunk size that minimises
	// the number of *screens* to show (total frames ÷ codes per screen), not
	// just the number of frames — a huge chunk means one giant code per screen
	// and the cycle takes forever. Try the scannable scales, pick the best.
	bestChunk, bestScale, bestScreens := wire.DefaultChunkSize, 4, 1<<30
	for s := 8; s >= 3; s-- {
		lo, hi := 64, wire.WholeMax
		for lo < hi {
			cs := (lo + hi + 1) / 2
			m.rebuild(cs)
			cols, rows := qrterm.GridFitPx(m.modules, s, aw, ah)
			if m.modules*s <= aw && m.modules*s <= ah && cols*rows >= 2 {
				lo = cs
			} else {
				hi = cs - 1
			}
		}
		m.rebuild(lo)
		cols, rows := qrterm.GridFitPx(m.modules, s, aw, ah)
		per := cols*rows - 1 // one cell is the header
		if per < 1 || m.modules*s > aw || m.modules*s > ah {
			continue
		}
		screens := (m.dataCount() + per - 1) / per
		if screens < bestScreens {
			bestChunk, bestScale, bestScreens = lo, s, screens
		}
	}
	m.rebuild(bestChunk)
	return bestScale
}

// withCaption returns grid with an 18px caption strip on top and the grid
// offset by (jx,jy) px inside a small margin.
func withCaption(grid *image.RGBA, s string, jx, jy int) *image.RGBA {
	const strip, margin = 18, 10
	gw, gh := grid.Rect.Dx(), grid.Rect.Dy()
	out := image.NewRGBA(image.Rect(0, 0, gw+margin, gh+strip+margin))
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
	for y := 0; y < gh; y++ {
		dy := y + strip + jy
		copy(out.Pix[dy*out.Stride+jx*4:dy*out.Stride+jx*4+gw*4],
			grid.Pix[y*grid.Stride:y*grid.Stride+gw*4])
	}
	return out
}
