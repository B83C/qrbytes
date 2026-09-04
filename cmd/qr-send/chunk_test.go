package main

import (
	"testing"

	"qr-clip/internal/wire"
)

func TestAutoChunkKeepsFrameCountSane(t *testing.T) {
	cases := []struct{ comp, maxFrames int }{
		{2000, 1},       // fits one 'W' frame
		{5 << 10, 40},   // ~5 KB
		{50 << 10, 80},  // ~50 KB
		{1 << 20, 400},  // 1 MB
		{5 << 20, 2000}, // 5 MB
	}
	for _, c := range cases {
		cs := autoChunk(c.comp)
		frames := (c.comp + cs - 1) / cs
		if cs > wire.WholeMax {
			t.Fatalf("comp=%d: chunk %d exceeds WholeMax", c.comp, cs)
		}
		if c.comp > wire.WholeMax && frames > c.maxFrames {
			t.Fatalf("comp=%d: %d frames (chunk %d), want <= %d", c.comp, frames, cs, c.maxFrames)
		}
	}
}
