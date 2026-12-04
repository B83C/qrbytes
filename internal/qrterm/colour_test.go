package qrterm

import (
	"image"
	"image/draw"
	"testing"

	"qr-clip/internal/wire"
)

func TestColourGridRoundTrip(t *testing.T) {
	comp := make([]byte, 3000)
	for i := range comp {
		comp[i] = byte(i*131 + i/7)
	}
	s := wire.NewStream(comp, 600, 0)
	// 5 frames: two cells, with the last blue layer empty
	want := []string{s.Header(3000, 0), s.Data(0), s.Data(1), s.Data(2), s.Data(3)}
	for _, scale := range []int{2, 3} {
		g, err := ColourGridImage(want, 2, scale)
		if err != nil {
			t.Fatal(err)
		}
		scr := image.NewRGBA(image.Rect(0, 0, 1280, 720))
		draw.Draw(scr, scr.Rect, image.White, image.Point{}, draw.Src)
		draw.Draw(scr, g.Rect.Add(image.Pt(100, 100)), g, image.Point{}, draw.Src)
		got := map[string]bool{}
		for _, x := range DecodeAll(scr, false) {
			got[x] = true
		}
		for i, w := range want {
			if !got[w] {
				t.Errorf("scale %d: frame %d not decoded", scale, i)
			}
		}
	}
}
