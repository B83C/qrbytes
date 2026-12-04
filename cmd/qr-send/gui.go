package main

import (
	"context"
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

// runGUI shows the QR codes in win. A whole-payload code is shown static; a
// chunk grid cycles whatever doesn't fit at once. It returns the paths of
// files dropped on the window (to send next), nil when the user quits, or an
// error if the window's connection died.
func runGUI(m model, win *xwin.Window) ([]string, error) {

	// The window manager sizes the window to fullscreen only after it is
	// mapped; laying out for the size we asked for can push the bottom row off.
	time.Sleep(settleTime)
	W, H := win.Size()
	aw, ah := usable(W, H, m.margin)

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

	// Only one GTK entry dialog may be open at a time.
	dialogCtx, cancelDialog := context.WithCancel(context.Background())
	defer cancelDialog()
	var dialog <-chan rangeDialogResult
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
		m.perData = clampPer(cols*rows*m.perCell()-1, m.maxPer, m.dataCount())
		if m.off >= m.dataCount() {
			m.off = 0
		}
		allFit = m.perData >= m.dataCount()
	}
	layout()

	shift := 0 // screens shown so far; rotates where each code is drawn
	redraw := func() {
		texts, first, last := m.screen()
		// Rotate every code, header included, through the positions and colour
		// layers: a spot the receiver can't read (a toast or remote toolbar on
		// top, a smudged corner) must not hide the same frame every time.
		if len(texts) > 1 {
			k := shift % len(texts)
			texts = append(append([]string{}, texts[k:]...), texts[:k]...)
		}
		render := qrterm.GridImage
		if m.perCell() > 1 && m.whole == "" {
			render = qrterm.ColourGridImage
		}
		grid, err := render(texts, m.cols, scale)
		if err != nil {
			return
		}
		status := fmt.Sprintf("qr-clip  %08x", m.id)
		if flash != "" && time.Since(flashAt) < 3*time.Second {
			status += "   ‹ " + flash + " ›"
		}
		switch {
		case m.whole == "":
			seqLo, seqHi := m.seqAt(first), m.seqAt(max(first, last-1))
			sub := ""
			if m.sel != nil {
				sub = fmt.Sprintf(" (resend %d)", len(m.sel))
			}
			what := fmt.Sprintf("seq %d-%d", seqLo, seqHi)
			if m.repairing() {
				what = "repair"
			}
			status += fmt.Sprintf("   %s / %d%s   cycle %d   %v/frame   chunk %d  scale %d   [Q]uit [o]nly [p]aste [space]pause [+/-]speed [ ][ ]chunk [<>]scale",
				what, m.total, sub, m.cycle, m.delay.Round(time.Millisecond), m.st.ChunkSize(), scale)
		default:
			status += "   whole payload — one screenshot   [Q]uit"
		}
		win.Blit(withCaption(grid, status))
		// encode the following screen now, off the UI loop
		following := m
		if allFit {
			following.cycle++
		} else {
			following.advance()
		}
		go func() {
			texts, _, _ := following.screen()
			qrterm.Prime(texts)
		}()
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

	dirty := false // a key changed something; redraw once input is drained
	for {
		if dirty && len(win.Events()) == 0 {
			dirty = false
			redraw()
		}
		select {
		case <-sigc:
			return nil, nil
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
				return nil, win.Err()
			case xwin.Drop:
				return e.Paths, nil
			case xwin.Resize:
				if w, h := win.Size(); w != W || h != H {
					// the chunk size is already in use by the receiver, so
					// only the scale and grid may change
					W, H = w, h
					aw, ah = usable(W, H, m.margin)
					scale = max(1, min(scale, fitScale(m.modules, aw, ah)))
					layout()
					dirty = true
				}
				win.Repaint()
			case xwin.Key:

				switch e.Rune {
				case 'Q', 0x1b:
					return nil, nil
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
					dirty = true
				case 'o', 'O':
					if m.whole == "" && dialog == nil {
						initial := ""
						if m.sel != nil {
							initial = wire.FormatRanges(m.sel)
						}
						results := make(chan rangeDialogResult, 1)
						dialog = results
						go func() { results <- rangeDialog(dialogCtx, initial) }()
					}

				case 'p', 'P', 0x16: // paste clipboard, apply as -only immediately
					if m.whole != "" {
						say("payload is a single QR — nothing to select")
						dirty = true
						break
					}
					b, err := sys.Paste()
					if err != nil {
						say("clipboard read failed: " + err.Error())
						dirty = true
						break
					}
					raw := sanitizeRanges(string(b))
					if _, perr := wire.ParseRanges(raw); perr != nil || raw == "" {
						say(fmt.Sprintf("clipboard has no seq list: %.24q", strings.TrimSpace(string(b))))
						dirty = true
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
					dirty = true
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
							dirty = true
						}
					}
				case '<', ',': // scale down
					if scale > 2 {
						scale--
						layout()
						say(fmt.Sprintf("scale %d", scale))
						dirty = true
					}
				case '>', '.': // scale up
					if m.modules*(scale+1) <= aw && m.modules*(scale+1) <= ah {
						scale++
						layout()
						say(fmt.Sprintf("scale %d", scale))
						dirty = true
					}
				}
			}
		case result := <-dialog:
			dialog = nil
			if result.err != nil {
				say(result.err.Error())
			} else if !result.cancelled {
				raw := strings.TrimSpace(result.value)
				if raw != "" && raw != "all" && raw != "*" {
					if _, err := wire.ParseRanges(raw); err != nil || raw == "" {
						say("invalid range list")
						redraw()
						continue
					}
				}
				editBuf = raw
				applyOnly()
				editBuf = ""
				if m.sel == nil {
					say(fmt.Sprintf("resending all %d", m.total))
				} else {
					say(fmt.Sprintf("resending %d: %s", len(m.sel), wire.FormatRanges(m.sel)))
				}
			}
			redraw()
		case <-tick.C:
			if paused || static || dialog != nil {
				continue
			}
			shift++
			if allFit {
				m.cycle++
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
			if cols*rows*m.perCell() >= m.dataCount()+1 {
				lo = cs // fits — try bigger chunks (fewer codes)
			} else {
				hi = cs - 1
			}
		}
		m.rebuild(lo)
		cols, rows := qrterm.GridFitPx(m.modules, s, aw, ah)
		if m.modules*s <= aw && m.modules*s <= ah && cols*rows*m.perCell() >= m.dataCount()+1 {
			return s // largest scale that fits everything on one screen
		}
	}

	// Doesn't fit one screen → it will cycle, so carry as many bytes per
	// screen as possible. Several mid-sized codes usually tile the screen far
	// better than a few of the largest, so try every QR version at each scale.
	bestChunk, bestScale, best := wire.DefaultChunkSize, 4, 0
	top, bottom := 8, 3
	if forceScale > 0 {
		top, bottom = forceScale, forceScale
	}
	for s := top; s >= bottom; s-- {
		for _, capacity := range qrCapacity {
			m.rebuild(capacity - frameOverhead)
			if m.modules*s > aw || m.modules*s > ah {
				break // versions only grow from here
			}
			cols, rows := qrterm.GridFitPx(m.modules, s, aw, ah)
			per := cols*rows*m.perCell() - 1 // one frame is the header
			if got := per * m.st.ChunkSize(); got > best {
				bestChunk, bestScale, best = m.st.ChunkSize(), s, got
			}
		}
	}
	m.rebuild(bestChunk)
	return bestScale
}

const frameOverhead = 13 // wire bytes per data frame besides the chunk

// qrCapacity is the byte capacity of QR versions 5-40 at EC level L.
var qrCapacity = []int{106, 134, 154, 192, 230, 271, 321, 367, 425, 458, 520, 586,
	644, 718, 792, 858, 929, 1003, 1091, 1171, 1273, 1367, 1465, 1528, 1628,
	1732, 1840, 1952, 2068, 2188, 2303, 2431, 2563, 2699, 2809, 2953}

const captionH = 18

const settleTime = 400 * time.Millisecond

// usable is the area the codes may take in a w×h window: margin percent (at
// least 16px) stays clear on every side, as remote-desktop viewers and window
// managers often clip the edges, and the caption needs its strip.
func usable(w, h, margin int) (aw, ah int) {
	mx := max(16, w*margin/100)
	my := max(16, h*margin/100)
	return max(1, w-2*mx), max(1, h-2*my-captionH)
}

// withCaption returns grid with a caption strip on top.
func withCaption(grid *image.RGBA, s string) *image.RGBA {
	gw, gh := grid.Rect.Dx(), grid.Rect.Dy()
	out := image.NewRGBA(image.Rect(0, 0, gw, gh+captionH))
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
		copy(out.Pix[(y+captionH)*out.Stride:], grid.Pix[y*grid.Stride:y*grid.Stride+gw*4])
	}
	return out
}
