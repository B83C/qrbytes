package qrterm

import (
	"image"
	"image/draw"
	"testing"

	xdraw "golang.org/x/image/draw"

	"qr-clip/internal/wire"
)

// A big single QR rescaled by a non-integer factor (remote-desktop fit-to-
// window) defeats the plain pass; some DecodeLevel rung must recover it.
func TestDecodeLevelRecoversRescaledQR(t *testing.T) {
	comp := make([]byte, 2800)
	for i := range comp {
		comp[i] = byte(i*131 + 7)
	}
	want := wire.NewStream(comp, 2800, 0).Data(0)
	g, err := GridImage([]string{want}, 1, 4)
	if err != nil {
		t.Fatal(err)
	}
	scr := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	draw.Draw(scr, scr.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(scr, g.Bounds().Add(image.Pt(600, 150)), g, image.Point{}, draw.Src)
	f := 0.9
	small := image.NewRGBA(image.Rect(0, 0, int(1920*f), int(1080*f)))
	xdraw.BiLinear.Scale(small, small.Bounds(), scr, scr.Bounds(), xdraw.Src, nil)

	for l := 0; l < Levels(); l++ {
		for _, got := range DecodeLevel(small, l) {
			if got == want {
				return
			}
		}
	}
	t.Fatal("no level decoded the rescaled QR")
}
