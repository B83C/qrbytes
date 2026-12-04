// Package qrterm renders QR codes as half-block terminal art and decodes every
// QR code present in an image.
//
// Half blocks (▀) put one QR module per character column and two per row. A
// terminal cell is roughly 1×2, so each module ends up square — which QR
// decoders require. (Quarter blocks would pack tighter but distort the grid.)
package qrterm

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"runtime"
	"strings"
	"sync"

	"github.com/makiuchi-d/gozxing"
	multiqr "github.com/makiuchi-d/gozxing/multi/qrcode"
	qrdec "github.com/makiuchi-d/gozxing/qrcode"
	qrgen "github.com/skip2/go-qrcode"
	xdraw "golang.org/x/image/draw"
)

const (
	quiet       = 4 // quiet-zone modules around each code (QR spec minimum)
	gutterCells = 2 // extra blank columns between codes in a row
	gutterRows  = 1 // extra blank text-rows between code rows
)

// grid is a dark-module matrix including its quiet border.
type grid struct {
	n  int // width == height in modules
	at func(x, y int) bool
}

// Encoding a large QR takes long enough to stall the sender's keyboard, and
// the same frames come round every cycle, so keep them.
const cacheMax = 1024

var (
	cacheMu sync.Mutex
	cache   = map[string]grid{}
)

func encode(text string) (grid, error) {
	cacheMu.Lock()
	g, ok := cache[text]
	cacheMu.Unlock()
	if ok {
		return g, nil
	}
	g, err := encodeNew(text)
	if err == nil {
		cacheMu.Lock()
		if len(cache) >= cacheMax {
			clear(cache)
		}
		cache[text] = g
		cacheMu.Unlock()
	}
	return g, err
}

// Prime encodes texts ahead of time so rendering them later is quick.
func Prime(texts []string) { encodeAll(texts) }

// encodeAll encodes texts across all cores.
func encodeAll(texts []string) ([]grid, error) {
	gs := make([]grid, len(texts))
	errs := make([]error, len(texts))
	slots := make(chan struct{}, runtime.NumCPU())
	var wg sync.WaitGroup
	for i, t := range texts {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			gs[i], errs[i] = encode(t)
			<-slots
		}()
	}
	wg.Wait()
	return gs, errors.Join(errs...)
}

func encodeNew(text string) (grid, error) {
	q, err := qrgen.New(text, qrgen.Low)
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

// Render encodes one text as a single half-block QR (no grid).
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

// cellCols / cellRows are a QR's on-screen size in characters: half blocks are
// one module wide and two module rows tall.
func cellCols(modules int) int { return modules }
func cellRows(modules int) int { return (modules + 1) / 2 }

// GridFit reports how many QR cells fit in a terminal of availCols × availRows
// character cells, given the QR module size.
func GridFit(modules, availCols, availRows int) (cols, rows int) {
	cols = (availCols + gutterCells) / (cellCols(modules) + gutterCells)
	rows = (availRows + gutterRows) / (cellRows(modules) + gutterRows)
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}
	return cols, rows
}

// Span returns the exact character width and line height RenderGrid produces for
// a cols×rows grid of `modules`-wide QR codes (a trailing gutter row included).
func Span(modules, cols, rows int) (w, h int) {
	w = cols*cellCols(modules) + (cols-1)*gutterCells
	h = rows*cellRows(modules) + rows*gutterRows
	return w, h
}

// RenderGrid lays out texts in a row-major grid `cols` wide. Every cell is the
// same-size QR (all wire frames are equal length); cells are separated by a
// white gutter so a screenshot decoder sees them as distinct codes. Each cell
// is drawn with ▀ — foreground = top module, background = bottom module.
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
	gutter := strings.Repeat(" ", gutterCells)
	rows := cellRows(maxN)

	var b strings.Builder
	for base := 0; base < len(gs); base += cols {
		line := gs[base:min(base+cols, len(gs))]
		for cy := 0; cy < rows; cy++ {
			y := cy * 2
			prevFG, prevBG := -1, -1
			for ci, g := range line {
				if ci > 0 {
					if prevBG != 107 || prevFG != 97 {
						b.WriteString("\x1b[97;107m")
						prevFG, prevBG = 97, 107
					}
					b.WriteString(gutter)
				}
				for x := 0; x < maxN; x++ {
					fg, bg := 97, 107 // bright white
					if dark(g, x, y) {
						fg = 30 // black top module
					}
					if dark(g, x, y+1) {
						bg = 40 // black bottom module
					}
					if fg != prevFG || bg != prevBG {
						fmt.Fprintf(&b, "\x1b[%d;%dm", fg, bg)
						prevFG, prevBG = fg, bg
					}
					b.WriteString("▀")
				}
			}
			b.WriteString("\x1b[0m\n")
		}
		for k := 0; k < gutterRows; k++ {
			b.WriteByte('\n')
		}
	}
	return b.String(), nil
}

func dark(g grid, x, y int) bool { return x < g.n && y < g.n && g.at(x, y) }

// gutterMods is the white gap between codes in a pixel grid, in modules (each
// code already carries a 4-module quiet border, so 2 here = 10 modules apart).
const gutterMods = 2

// GridFitPx reports how many `modules`-wide QR cells at `scale` px/module fit a
// canvas of availW × availH pixels.
func GridFitPx(modules, scale, availW, availH int) (cols, rows int) {
	cell := modules * scale
	gut := gutterMods * scale
	cols = (availW + gut) / (cell + gut)
	rows = (availH + gut) / (cell + gut)
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}
	return cols, rows
}

// GridImage renders texts as a cols-wide grid of QR codes, each module `scale`
// pixels, black on white.
func GridImage(texts []string, cols, scale int) (*image.RGBA, error) {
	if cols < 1 {
		cols = 1
	}
	if scale < 1 {
		scale = 1
	}
	gs, err := encodeAll(texts)
	if err != nil {
		return nil, err
	}
	maxN := 0
	for _, g := range gs {
		maxN = max(maxN, g.n)
	}
	rows := (len(gs) + cols - 1) / cols
	cell := maxN * scale
	gut := gutterMods * scale
	w := cols*cell + (cols-1)*gut
	h := rows*cell + (rows-1)*gut

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 0xff // white, opaque
	}
	black := color.RGBA{0, 0, 0, 255}
	for i, g := range gs {
		ox := (i % cols) * (cell + gut)
		oy := (i / cols) * (cell + gut)
		for my := 0; my < maxN; my++ {
			for mx := 0; mx < maxN; mx++ {
				if !dark(g, mx, my) {
					continue
				}
				px0, py0 := ox+mx*scale, oy+my*scale
				for y := py0; y < py0+scale; y++ {
					for x := px0; x < px0+scale; x++ {
						img.SetRGBA(x, y, black)
					}
				}
			}
		}
	}
	return img, nil
}

// ISO-8859-1 so every QR byte comes back as one rune 0-255 (frames carry raw
// binary, not text). TRY_HARDER added only on the slow pass.
func decodeHints(hard bool) map[gozxing.DecodeHintType]interface{} {
	h := map[gozxing.DecodeHintType]interface{}{
		gozxing.DecodeHintType_CHARACTER_SET: "ISO-8859-1",
	}
	if hard {
		h[gozxing.DecodeHintType_TRY_HARDER] = true
	}
	return h
}

// DecodeAll returns the raw text of every QR code found in img (each rune is
// one source byte). hard adds the TRY_HARDER pass.
//
// It runs the multi-QR reader (for tiled grids) and the single-QR reader (much
// better at one large, centred code — the whole-payload case) and merges the
// results, so a lone clipboard QR that the multi reader misses still decodes.
func DecodeAll(img image.Image, hard bool) []string {
	return textsOf(find(toRGBA(img), 1, hard))
}

// ladder is the resample factors DecodeLevel tries, in order. gozxing's QR
// sampler is fragile when the screenshot isn't an integer multiple of the
// sender's pixel grid (remote desktop "fit to window", HiDPI scaling): a big
// code can fail at 0.9x or 1.1x and decode fine after a resample. No single
// factor wins everywhere, so escalate through several.
var ladder = []float64{2, 1.5, 0.75, 3, 1.25, 2.5, 0.5}

// Levels is the number of distinct DecodeLevel passes (level 0 = as captured).
func Levels() int { return len(ladder) + 1 }

// DecodeLevel is DecodeAll for escalation: level 0 is the plain pass, level n>0
// resamples the screenshot by ladder[n-1] first. Callers escalate when the
// plain pass stops yielding new codes.
func DecodeLevel(img image.Image, level int) []string {
	return textsOf(findLevel(toRGBA(img), level))
}

func textsOf(found []located) []string {
	var out []string
	for _, f := range found {
		out = append(out, f.text)
	}
	return out
}

func findLevel(m *image.RGBA, level int) []located {
	if level <= 0 || level > len(ladder) {
		return find(m, 1, level > 0)
	}
	return find(m, ladder[level-1], true)
}

// find searches the whole image, resampled by f, splitting colour channels.
func find(m *image.RGBA, f float64, hard bool) []located {
	if !hasColour(m) {
		return decodeBitmap(m, f, hard)
	}
	var res [Layers][]located
	var wg sync.WaitGroup
	for k := range res {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res[k] = decodeBitmap(channel(m, k), f, hard)
		}()
	}
	wg.Wait()
	seen := map[string]bool{}
	var out []located
	for _, r := range res {
		for _, l := range r {
			if !seen[l.text] {
				seen[l.text] = true
				out = append(out, l)
			}
		}
	}
	return out
}

func decodeBitmap(img image.Image, f float64, hard bool) []located {
	if f != 1 {
		b := img.Bounds()
		w, h := int(float64(b.Dx())*f), int(float64(b.Dy())*f)
		if w < 64 || h < 64 {
			return nil
		}
		g := image.NewGray(image.Rect(0, 0, w, h))
		xdraw.CatmullRom.Scale(g, g.Bounds(), img, b, xdraw.Src, nil)
		img = g
	}
	// readers per call: channels are decoded concurrently
	multiReader := multiqr.NewQRCodeMultiReader()
	singleReader := qrdec.NewQRCodeReader()
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return nil
	}

	seen := map[string]bool{}
	var out []located
	add := func(res *gozxing.Result) {
		r := latin1Raw(res.GetText())
		if !seen[r] {
			seen[r] = true
			out = append(out, located{r, spotOf(res, f)})
		}
	}

	if results, err := multiReader.DecodeMultiple(bmp, decodeHints(hard)); err == nil {
		for _, r := range results {
			add(r)
		}
	}
	// the single reader catches a lone large code the multi reader misses. Skip
	// it once codes were found: on a grid it only fails, slowly.
	if len(out) > 0 {
		return out
	}
	// plain pass and, if nothing, the TRY_HARDER pass
	if r, err := singleReader.Decode(bmp, decodeHints(false)); err == nil {
		add(r)
	} else if r, err := singleReader.Decode(bmp, decodeHints(true)); err == nil {
		add(r)
	}
	return out
}

// latin1Raw turns a gozxing ISO-8859-1 result (one rune per source byte) into a
// Go string holding those exact bytes, so []byte(x) recovers the frame.
func latin1Raw(s string) string {
	b := make([]byte, 0, len(s))
	for _, r := range s {
		b = append(b, byte(r))
	}
	return string(b)
}
