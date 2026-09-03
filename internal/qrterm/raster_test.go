package qrterm

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"qr-clip/internal/wire"
)

// glyphMask reverses the `quarter` table: block glyph -> 4-bit quadrant mask.
var glyphMask = func() map[rune]int {
	m := map[rune]int{}
	for mask, g := range quarter {
		m[[]rune(g)[0]] = mask
	}
	return m
}()

// rasterize turns RenderGrid's ANSI output back into a black/white image, the
// way a terminal + screenshot would. cell = pixels per character.
func rasterize(ansi string, cell int) image.Image {
	// drop CSI escape sequences
	var clean strings.Builder
	for i := 0; i < len(ansi); i++ {
		if ansi[i] == 0x1b && i+1 < len(ansi) && ansi[i+1] == '[' {
			j := i + 2
			for j < len(ansi) && !(ansi[j] >= '@' && ansi[j] <= '~') {
				j++
			}
			i = j
			continue
		}
		clean.WriteByte(ansi[i])
	}
	lines := strings.Split(strings.TrimRight(clean.String(), "\n"), "\n")
	w := 0
	for _, ln := range lines {
		if n := len([]rune(ln)); n > w {
			w = n
		}
	}
	h := len(lines)
	img := image.NewGray(image.Rect(0, 0, w*cell, h*cell))
	// white background
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	half := cell / 2
	for ly, ln := range lines {
		for lx, r := range []rune(ln) {
			mask, ok := glyphMask[r]
			if !ok { // treat unknown (e.g. space already mapped) as blank
				continue
			}
			ox, oy := lx*cell, ly*cell
			paint := func(qx, qy, qw, qh int) {
				for y := oy + qy; y < oy+qy+qh; y++ {
					for x := ox + qx; x < ox+qx+qw; x++ {
						img.SetGray(x, y, color.Gray{Y: 0})
					}
				}
			}
			if mask&1 != 0 {
				paint(0, 0, half, half)
			}
			if mask&2 != 0 {
				paint(half, 0, cell-half, half)
			}
			if mask&4 != 0 {
				paint(0, half, half, cell-half)
			}
			if mask&8 != 0 {
				paint(half, half, cell-half, cell-half)
			}
		}
	}
	return img
}

// The end-to-end renderer test the raw-raster integration tests skip: encode
// real wire frames, render the grid, rasterize it as a screenshot would, and
// decode every code back.
func TestRenderGridRasterRoundTrip(t *testing.T) {
	comp := make([]byte, 6000)
	for i := range comp {
		comp[i] = byte(i*7 + 3)
	}
	id := wire.StreamID(comp)
	total := wire.NumChunks(len(comp))

	texts := []string{wire.EncodeHeader(wire.Header{StreamID: id, TotalChunks: total, OrigLen: 6000, CompLen: len(comp)})}
	for seq := 0; seq < total && seq < 5; seq++ {
		texts = append(texts, wire.EncodeData(id, seq, comp))
	}

	ansi, err := RenderGrid(texts, 3)
	if err != nil {
		t.Fatal(err)
	}
	for _, cell := range []int{8, 10} {
		img := rasterize(ansi, cell)
		got := DecodeAll(img, false)
		set := map[string]bool{}
		for _, g := range got {
			set[g] = true
		}
		for i, want := range texts {
			if !set[want] {
				t.Fatalf("cell=%d: frame %d/%d not decoded from rendered grid (got %d/%d)",
					cell, i, len(texts), len(got), len(texts))
			}
		}
	}
}

func TestRenderGridSingleCellScans(t *testing.T) {
	comp := make([]byte, 300)
	for i := range comp {
		comp[i] = byte(i)
	}
	txt := wire.EncodeData(wire.StreamID(comp), 0, comp)
	ansi, err := Render(txt)
	if err != nil {
		t.Fatal(err)
	}
	img := rasterize(ansi, 8)
	got := DecodeAll(img, false)
	if len(got) != 1 || got[0] != txt {
		t.Fatalf("got %d results, want the one frame back", len(got))
	}
}
