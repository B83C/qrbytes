// Package qrterm renders QR codes as half-block terminal art and decodes every
// QR code present in an image.
package qrterm

import (
	"image"
	"strconv"

	"github.com/makiuchi-d/gozxing"
	multiqr "github.com/makiuchi-d/gozxing/multi/qrcode"
	qrgen "github.com/skip2/go-qrcode"
)

// Render encodes text as a QR code and returns it as Unicode half-block rows
// (two QR rows per text row) with a 4-module quiet border. Each cell is a '▀'
// whose foreground is the top pixel and background is the bottom pixel, so the
// output is dense but still scannable from a screenshot.
func Render(text string) (string, error) {
	q, err := qrgen.New(text, qrgen.Medium)
	if err != nil {
		return "", err
	}
	q.DisableBorder = true
	m := q.Bitmap() // [][]bool, true = dark module

	const quiet = 4
	size := len(m) + quiet*2
	dark := func(x, y int) bool {
		x -= quiet
		y -= quiet
		if x < 0 || y < 0 || x >= len(m) || y >= len(m) {
			return false // quiet zone is light
		}
		return m[y][x]
	}

	const upperHalf = "▀" // ▀

	var b []byte
	for y := 0; y < size; y += 2 {
		prevFG, prevBG := -1, -1
		for x := 0; x < size; x++ {
			fg := 97 // bright white
			if dark(x, y) {
				fg = 30 // black
			}
			bg := 107 // bright white bg
			if y+1 < size && dark(x, y+1) {
				bg = 40 // black bg
			}
			if fg != prevFG || bg != prevBG {
				b = append(b, "\x1b["...)
				b = strconv.AppendInt(b, int64(fg), 10)
				b = append(b, ';')
				b = strconv.AppendInt(b, int64(bg), 10)
				b = append(b, 'm')
				prevFG, prevBG = fg, bg
			}
			b = append(b, upperHalf...)
		}
		b = append(b, "\x1b[0m\n"...)
	}
	return string(b), nil
}

var multiReader = multiqr.NewQRCodeMultiReader()

var decodeHints = map[gozxing.DecodeHintType]interface{}{
	gozxing.DecodeHintType_TRY_HARDER: true,
}

// DecodeAll returns the text of every QR code found in img (best effort, no
// error: a frame with no readable code just yields nil).
func DecodeAll(img image.Image) []string {
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return nil
	}
	results, err := multiReader.DecodeMultiple(bmp, decodeHints)
	if err != nil || len(results) == 0 {
		return nil
	}
	out := make([]string, 0, len(results))
	for _, r := range results {
		out = append(out, r.GetText())
	}
	return out
}
