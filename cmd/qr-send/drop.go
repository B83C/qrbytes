package main

import (
	"image"
	"image/color"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"

	"qr-clip/internal/xwin"
)

// waitForDrop shows instructions in win until files are dropped on it (their
// paths), V asks for the clipboard (clip), or the user quits (nil, false).
func waitForDrop(win *xwin.Window) (paths []string, clip bool) {
	show := func() {
		w, _ := win.Size()
		win.Blit(bigText([]string{
			"qr-clip",
			"",
			"Drop files or folders here to send them.",
			"V sends the clipboard text.   Esc quits.",
		}, max(2, w/700)))
	}
	show()
	for e := range win.Events() {
		switch e.Kind {
		case xwin.Close:
			return nil, false
		case xwin.Drop:
			return e.Paths, false
		case xwin.Resize:
			show()
		case xwin.Key:
			switch e.Rune {
			case 'v', 'V', 0x16:
				return nil, true
			case 'Q', 'q', 0x1b:
				return nil, false
			}
		}
	}
	return nil, false
}

// bigText renders lines in the built-in bitmap font, magnified k times.
func bigText(lines []string, k int) *image.RGBA {
	const lineH, charW = 18, 7
	w := 0
	for _, l := range lines {
		w = max(w, len(l)*charW)
	}
	small := image.NewRGBA(image.Rect(0, 0, w+8, len(lines)*lineH+8))
	for i := range small.Pix {
		small.Pix[i] = 0xff
	}
	d := font.Drawer{Dst: small, Src: image.NewUniform(color.RGBA{0, 0, 0, 255}), Face: basicfont.Face7x13}
	for i, l := range lines {
		d.Dot = fixed.P(4, 4+13+i*lineH)
		d.DrawString(l)
	}
	out := image.NewRGBA(image.Rect(0, 0, small.Rect.Dx()*k, small.Rect.Dy()*k))
	for y := range out.Rect.Dy() {
		for x := range out.Rect.Dx() {
			copy(out.Pix[out.PixOffset(x, y):][:4], small.Pix[small.PixOffset(x/k, y/k):][:4])
		}
	}
	return out
}
