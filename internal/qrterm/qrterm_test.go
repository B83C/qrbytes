package qrterm

import (
	"image"
	"image/color"
	"strings"
	"testing"

	qrgen "github.com/skip2/go-qrcode"
)

// render a QR to a real raster image and make sure DecodeAll reads it back
func TestEncodeRasterDecode(t *testing.T) {
	want := "H4sIAAAA-test-payload-0123456789/+abcXYZ"
	png, err := qrgen.New(want, qrgen.Medium)
	if err != nil {
		t.Fatal(err)
	}
	png.DisableBorder = false
	img := png.Image(512)
	got := DecodeAll(img, false)
	if len(got) != 1 || got[0] != want {
		t.Fatalf("got %#v want [%q]", got, want)
	}
}

func TestRenderShape(t *testing.T) {
	s, err := Render("hello world")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s, "▀") || !strings.Contains(s, "\x1b[0m") {
		t.Fatalf("render missing expected tokens")
	}
}

// two QRs side by side in one image
func TestDecodeMultiple(t *testing.T) {
	a, _ := qrgen.New("frame-AAAA", qrgen.Medium)
	b, _ := qrgen.New("frame-BBBB", qrgen.Medium)
	ia, ib := a.Image(300), b.Image(300)
	canvas := image.NewRGBA(image.Rect(0, 0, 700, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 700; x++ {
			canvas.Set(x, y, color.White)
		}
	}
	for y := 0; y < 300; y++ {
		for x := 0; x < 300; x++ {
			canvas.Set(x+20, y+20, ia.At(x, y))
			canvas.Set(x+380, y+20, ib.At(x, y))
		}
	}
	got := DecodeAll(canvas, false)
	if len(got) != 2 {
		t.Fatalf("got %#v", got)
	}
}
