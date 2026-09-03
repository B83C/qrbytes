// Package qrterm renders QR codes as quarter-block terminal art and decodes every
// QR code present in an image.
package qrterm

import (
	"image"
	"strings"

	"github.com/makiuchi-d/gozxing"
	multiqr "github.com/makiuchi-d/gozxing/multi/qrcode"
	qrgen "github.com/skip2/go-qrcode"
)

const (
	quiet       = 2 // quiet-zone modules around each code (spec minimum is 4; 2 is fine on-screen)
	gutterCells = 2 // blank module-columns between codes in a row
	gutterRows  = 1 // blank text-rows between code rows
)

// grid is a dark-module matrix including its quiet border.
type grid struct {
	n  int // width == height in modules
	at func(x, y int) bool
}

func encode(text string) (grid, error) {
	q, err := qrgen.New(text, qrgen.Medium)
	if err != nil {
		return grid{}, err
	}
	q.DisableBorder = true
	m := q.Bitmap()
	n := len(m) + quiet*2
	return grid{
		n: n,
		at: func(x, y int) bool {
			x -= quiet
			y -= quiet
			if x < 0 || y < 0 || x >= len(m) || y >= len(m) {
				return false
			}
			return m[y][x]
		},
	}, nil
}

// Render encodes one text as one quarter-block QR (no grid).
func Render(text string) (string, error) { return RenderGrid([]string{text}, 1) }

// Modules returns the QR width in modules (including the quiet border) for text.
// Every wire frame is the same byte length, so one call describes them all.
func Modules(text string) (int, error) {
	g, err := encode(text)
	if err != nil {
		return 0, err
	}
	return g.n, nil
}

// cellChars is the on-screen size (characters, square) of a QR that is `modules`
// wide, rendered with quarter blocks (2x2 modules per character).
func cellChars(modules int) int { return (modules + 1) / 2 }

// GridFit reports how many QR cells fit in a terminal of availCols × availRows
// character cells, given the QR module size.
func GridFit(modules, availCols, availRows int) (cols, rows int) {
	c := cellChars(modules)
	cols = (availCols + gutterCells) / (c + gutterCells)
	rows = (availRows + gutterRows) / (c + gutterRows)
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}
	return cols, rows
}

// quarter maps a 4-bit quadrant mask (1=TL 2=TR 4=BL 8=BR, bit set = dark) to
// the Unicode block glyph that fills those quadrants. Rendered black-on-white,
// so one character carries a 2x2 block of QR modules.
var quarter = [16]string{
	" ", "▘", "▝", "▀",
	"▖", "▌", "▞", "▛",
	"▗", "▚", "▐", "▜",
	"▄", "▙", "▟", "█",
}

// RenderGrid lays out texts in a row-major grid `cols` wide. Every cell is the
// same-size QR (all wire frames are equal length); cells are separated by a
// white gutter so a screenshot decoder sees them as distinct codes.
func RenderGrid(texts []string, cols int) (string, error) {
	if cols < 1 {
		cols = 1
	}
	gs := make([]grid, len(texts))
	maxN := 0
	for i, t := range texts {
		g, err := encode(t)
		if err != nil {
			return "", err
		}
		gs[i] = g
		if g.n > maxN {
			maxN = g.n
		}
	}
	rowChars := cellChars(maxN)
	gutter := strings.Repeat(" ", gutterCells)

	var b strings.Builder
	b.WriteString("\x1b[30;107m") // black on white for the whole block
	for base := 0; base < len(gs); base += cols {
		line := gs[base:min(base+cols, len(gs))]
		for cy := 0; cy < rowChars; cy++ {
			y := cy * 2
			for ci, g := range line {
				if ci > 0 {
					b.WriteString(gutter)
				}
				for cx := 0; cx < rowChars; cx++ {
					x := cx * 2
					mask := 0
					if dark(g, x, y) {
						mask |= 1
					}
					if dark(g, x+1, y) {
						mask |= 2
					}
					if dark(g, x, y+1) {
						mask |= 4
					}
					if dark(g, x+1, y+1) {
						mask |= 8
					}
					b.WriteString(quarter[mask])
				}
			}
			b.WriteByte('\n')
		}
		for k := 0; k < gutterRows; k++ {
			b.WriteByte('\n')
		}
	}
	b.WriteString("\x1b[0m")
	return b.String(), nil
}

func dark(g grid, x, y int) bool { return x < g.n && y < g.n && g.at(x, y) }

var multiReader = multiqr.NewQRCodeMultiReader()

var hardHints = map[gozxing.DecodeHintType]interface{}{
	gozxing.DecodeHintType_TRY_HARDER: true,
}

// DecodeAll returns the text of every QR code found in img. hard adds the
// TRY_HARDER pass (slower — use only when the fast pass keeps coming up empty).
func DecodeAll(img image.Image, hard bool) []string {
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return nil
	}
	hints := map[gozxing.DecodeHintType]interface{}{}
	if hard {
		hints = hardHints
	}
	results, err := multiReader.DecodeMultiple(bmp, hints)
	if err != nil || len(results) == 0 {
		return nil
	}
	out := make([]string, 0, len(results))
	for _, r := range results {
		out = append(out, r.GetText())
	}
	return out
}
