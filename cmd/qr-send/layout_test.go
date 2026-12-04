package main

import (
	"image"
	"image/draw"
	"math/rand"
	"testing"

	"qr-clip/internal/qrterm"
)

// The picked layout must fill most of the screen, fit it, and be readable.
func TestFitDenseFillsScreen(t *testing.T) {
	comp := make([]byte, 400_000)
	rand.New(rand.NewSource(1)).Read(comp)
	for _, layers := range []int{1, 3} {
		const w, h = 1920, 1080
		aw, ah := usable(w, h, 3)
		m := model{comp: comp, origLen: len(comp), layers: layers, withHeaderCell: true}
		s := fitDense(&m, aw, ah, 0)
		cols, rows := qrterm.GridFitPx(m.modules, s, aw, ah)
		m.perData = cols*rows*layers - 1
		if got := m.perData * m.st.ChunkSize(); got < layers*11_000 {
			t.Errorf("layers %d: only %d bytes per screen", layers, got)
		}
		texts, _, _ := m.screen()
		render := qrterm.GridImage
		if layers > 1 {
			render = qrterm.ColourGridImage
		}
		g, err := render(texts, cols, s)
		if err != nil {
			t.Fatal(err)
		}
		if g.Rect.Dx() > aw || g.Rect.Dy() > ah {
			t.Fatalf("layers %d: grid %v overflows %dx%d", layers, g.Rect.Size(), aw, ah)
		}
		scr := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(scr, scr.Rect, image.White, image.Point{}, draw.Src)
		framed := withCaption(g, "caption")
		// centred, as the window paints it: every side keeps its margin
		at := image.Pt((w-framed.Rect.Dx())/2, (h-framed.Rect.Dy())/2)
		if at.X < 16 || at.Y < 16 {
			t.Fatalf("layers %d: margin only %v", layers, at)
		}
		draw.Draw(scr, framed.Rect.Add(at), framed, image.Point{}, draw.Src)

		// as the receiver does: tracked decoding with escalating passes
		tr, seen := qrterm.NewTracker(), map[string]bool{}
		grabs := 0
		for ; grabs < 24 && len(seen) < len(texts); grabs++ {
			level := 0
			if grabs%2 == 1 {
				level = 1 + (grabs/2)%(qrterm.Levels()-1)
			}
			for _, x := range tr.Decode("a", scr, level) {
				seen[x] = true
			}
		}
		t.Logf("layers %d: scale %d %dx%d chunk %d, %d/%d codes after %d grabs",
			layers, s, cols, rows, m.st.ChunkSize(), len(seen), len(texts), grabs)
		if len(seen) < len(texts)*9/10 {
			t.Errorf("layers %d: read %d/%d", layers, len(seen), len(texts))
		}
	}
}
