package qrterm

import (
	"image"
	"image/draw"
	"testing"

	"qr-clip/internal/wire"
)

func TestTrackerReadsNewContentAtLearnedSpots(t *testing.T) {
	comp := make([]byte, 12000)
	for i := range comp {
		comp[i] = byte(i*131 + i/7)
	}
	s := wire.NewStream(comp, 600, 0)
	screen := func(first int, colour bool) (*image.RGBA, []string) {
		n, render := 4, GridImage
		if colour {
			n, render = 12, ColourGridImage
		}
		var texts []string
		for i := range n {
			texts = append(texts, s.Data(first+i))
		}
		g, err := render(texts, 2, 3)
		if err != nil {
			t.Fatal(err)
		}
		scr := image.NewRGBA(image.Rect(0, 0, 1280, 800))
		draw.Draw(scr, scr.Rect, image.White, image.Point{}, draw.Src)
		draw.Draw(scr, g.Rect.Add(image.Pt(40, 30)), g, image.Point{}, draw.Src)
		return scr, texts
	}
	for _, colour := range []bool{false, true} {
		tr := NewTracker()
		first, _ := screen(0, colour)
		tr.Decode("a", first, 0)
		if len(tr.spots["a"]) != 4 {
			t.Fatalf("colour=%v: learned %d spots, want 4", colour, len(tr.spots["a"]))
		}
		next, want := screen(8, colour)
		got, complete := decodeSpots(next, tr.spots["a"])
		if !complete || len(got) != len(want) {
			t.Fatalf("colour=%v: tracked decode got %d/%d complete=%v", colour, len(got), len(want), complete)
		}
	}
}
