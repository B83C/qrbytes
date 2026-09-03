package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"qr-clip/internal/collector"
)

// uiActive reports whether a live status view should be drawn (stdout is a
// terminal — e.g. qr-recv running inside a small floating window).
func uiActive() bool { return term.IsTerminal(int(os.Stdout.Fd())) }

func termSize() (w, h int) {
	if ww, hh, err := term.GetSize(int(os.Stdout.Fd())); err == nil && ww > 4 {
		return ww, hh
	}
	return 60, 12
}

const (
	uiEnter = "\x1b[?1049h\x1b[?25l"
	uiExit  = "\x1b[?1049l\x1b[?25h\x1b[0m"
)

// drawStatus paints a compact progress view: a header line, a bar, and a
// per-chunk minimap (█ have, · missing, ▒ = partial when downsampled).
func drawStatus(c *collector.Collector, start time.Time, extractTo string) {
	w, h := termSize()
	if w < 12 {
		w = 12
	}
	var b strings.Builder
	b.WriteString("\x1b[H\x1b[2J")

	id, total, got := "scanning…", 0, c.Count()
	if c.Locked() {
		id = fmt.Sprintf("%08x", c.StreamID)
		total = c.Total
	}

	head := fmt.Sprintf("qr-clip %s  cyc %d  %s", id, c.SenderCycle,
		time.Since(start).Round(time.Second))
	if extractTo != "" {
		head += "  → " + extractTo
	}
	b.WriteString(clip(head, w) + "\n")

	count := fmt.Sprintf(" %d/%d", got, total)
	barW := w - len(count)
	if barW < 4 {
		barW = 4
	}
	filled := 0
	if total > 0 {
		filled = got * barW / total
	}
	b.WriteString(strings.Repeat("█", filled))
	b.WriteString(strings.Repeat("░", barW-filled))
	b.WriteString(count + "\n")

	if total > 0 {
		rows := h - 3
		if rows < 1 {
			rows = 1
		}
		per := 1
		if total > w*rows {
			per = (total + w*rows - 1) / (w * rows)
		}
		n := (total + per - 1) / per
		for i := 0; i < n; i++ {
			lo, hi := i*per, min(i*per+per, total)
			have := 0
			for s := lo; s < hi; s++ {
				if c.Has(s) {
					have++
				}
			}
			switch {
			case have == hi-lo:
				b.WriteString("█")
			case have == 0:
				b.WriteString("·")
			default:
				b.WriteString("▒")
			}
			if (i+1)%w == 0 && i+1 < n {
				b.WriteString("\n")
			}
		}
	}
	fmt.Print(b.String())
}

func clip(s string, w int) string {
	if len([]rune(s)) <= w {
		return s
	}
	r := []rune(s)
	return string(r[:w-1]) + "…"
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
