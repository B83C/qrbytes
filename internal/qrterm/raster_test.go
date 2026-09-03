package qrterm

import (
	"image"
	"image/color"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"qr-clip/internal/wire"
)

var sgrRe = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

// rasterize turns RenderGrid's half-block ANSI output back into a black/white
// image, the way a terminal + screenshot would. `cell` is pixels per character
// column; rows are 2*cell tall so modules come out square.
func rasterize(ansi string, cell int) image.Image {
	type px struct{ top, bot bool } // true = dark
	var lines [][]px
	fg, bg := false, false // current SGR: dark?

	for _, raw := range strings.Split(ansi, "\n") {
		var row []px
		i := 0
		for i < len(raw) {
			if loc := sgrRe.FindStringIndex(raw[i:]); loc != nil && loc[0] == 0 {
				for _, p := range strings.Split(sgrRe.FindStringSubmatch(raw[i:])[1], ";") {
					switch p {
					case "30", "40":
						if p == "30" {
							fg = true
						} else {
							bg = true
						}
					case "97", "107", "0", "":
						if p == "97" || p == "0" || p == "" {
							fg = false
						}
						if p == "107" || p == "0" || p == "" {
							bg = false
						}
					}
				}
				i += loc[1]
				continue
			}
			r, sz := utf8.DecodeRuneInString(raw[i:])
			i += sz
			switch r {
			case '▀':
				row = append(row, px{fg, bg})
			case ' ':
				row = append(row, px{false, false})
			default:
				row = append(row, px{false, false})
			}
		}
		lines = append(lines, row)
	}

	w := 0
	for _, r := range lines {
		if len(r) > w {
			w = len(r)
		}
	}
	h := len(lines)
	img := image.NewGray(image.Rect(0, 0, w*cell, h*2*cell))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	fillRect := func(x0, y0, x1, y1 int) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				img.SetGray(x, y, color.Gray{Y: 0})
			}
		}
	}
	for ly, row := range lines {
		for lx, p := range row {
			ox, oy := lx*cell, ly*2*cell
			if p.top {
				fillRect(ox, oy, ox+cell, oy+cell)
			}
			if p.bot {
				fillRect(ox, oy+cell, ox+cell, oy+2*cell)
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
	s := wire.NewStream(comp, 0, 0)
	total := s.NumChunks()

	texts := []string{s.Header(6000, 0)}
	for seq := 0; seq < total && seq < 4; seq++ {
		texts = append(texts, s.Data(seq))
	}

	ansi, err := RenderGrid(texts, 3)
	if err != nil {
		t.Fatal(err)
	}
	for _, cell := range []int{3, 4, 6} {
		img := rasterize(ansi, cell)
		set := map[string]bool{}
		for _, g := range DecodeAll(img, false) {
			set[g] = true
		}
		for i, want := range texts {
			if !set[want] {
				t.Fatalf("cell=%d: frame %d/%d not decoded from rendered grid", cell, i, len(texts))
			}
		}
	}
}

func TestRenderGridSingleCellScans(t *testing.T) {
	comp := make([]byte, 300)
	for i := range comp {
		comp[i] = byte(i)
	}
	txt := wire.NewStream(comp, 0, 0).Data(0)
	ansi, err := Render(txt)
	if err != nil {
		t.Fatal(err)
	}
	img := rasterize(ansi, 4)
	got := DecodeAll(img, false)
	if len(got) != 1 || got[0] != txt {
		t.Fatalf("got %d results, want the one frame back", len(got))
	}
}
