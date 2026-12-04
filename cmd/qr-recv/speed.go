package main

import (
	"fmt"
	"time"
)

// speedSummary is the average rate of a finished transfer. fresh is the share
// of the payload received in this run (resumed chunks don't count). It reports
// the original size, i.e. after decompression, and the wire rate beside it.
func speedSummary(origLen, compLen int, fresh float64, took time.Duration) string {
	secs := max(took.Seconds(), 0.001)
	return fmt.Sprintf("%s/s (%s/s compressed) · %s in %s",
		size(float64(origLen)*fresh/secs), size(float64(compLen)*fresh/secs),
		size(float64(origLen)), took.Round(100*time.Millisecond))
}

func size(n float64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", n/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", n/(1<<10))
	}
	return fmt.Sprintf("%.0f B", n)
}

// pace counts how many grabs saw each frame, to tell whether the sender's
// -delay suits the link: frames seen once are being missed between grabs,
// frames seen many times mean the sender could go faster.
type pace struct{ seen map[string]int }

func (p *pace) saw(text string) {
	if p.seen == nil {
		p.seen = map[string]int{}
	}
	p.seen[text]++
}

// hint is advice for the sender, or "" when the pace is about right.
func (p *pace) hint() string {
	if len(p.seen) < 6 {
		return ""
	}
	once, many := 0, 0
	for _, n := range p.seen {
		switch {
		case n == 1:
			once++
		case n >= 4:
			many++
		}
	}
	switch {
	case once*2 > len(p.seen):
		return "tip: frames flashed past — slow the sender (- key or a larger -delay)"
	case many*4 > len(p.seen)*3:
		return "tip: the link kept up easily — the sender can go faster (+ key or -delay 400ms)"
	}
	return ""
}
