package qrterm

import (
	"image"
	"image/color"
	"image/color/palette"
	"image/draw"
	"image/gif"
	"io"
)

// The link probe measures, over a real remote-desktop link, which module sizes
// survive for plain codes versus three codes layered in the R, G and B
// channels. It is an animated GIF (lossless here, viewable anywhere) so the
// link has to keep re-encoding changing content, as in a real transfer; a still
// image would be progressively refined and look better than it is.

// ProbeScales are the pixels-per-module sizes the probe shows, one row each.
var ProbeScales = []int{2, 3, 4}

const (
	probeBytes  = 400
	probeFrames = 2
	probeGap    = 24
)

// probeText is a deterministic payload. The leading 'P' keeps it from being
// taken for a transfer frame.
func probeText(frame, row, layer int) string {
	b := make([]byte, probeBytes)
	x := uint32(frame*100+row*10+layer+1) * 2654435761
	for i := range b {
		x = x*1664525 + 1013904223
		b[i] = byte(x >> 24)
	}
	b[0] = 'P'
	return string(b)
}

// layer 0 is the mono code; layers 1-3 are the red, green and blue codes.
func probeFrame(frame int) (*image.RGBA, error) {
	var rows [][2]*image.RGBA
	width, height := 0, probeGap
	for row, sc := range ProbeScales {
		var g [4]*image.RGBA
		for layer := range g {
			img, err := GridImage([]string{probeText(frame, row, layer)}, 1, sc)
			if err != nil {
				return nil, err
			}
			g[layer] = img
		}
		mix := image.NewRGBA(g[1].Rect)
		for i := 0; i < len(mix.Pix); i += 4 {
			mix.Pix[i], mix.Pix[i+1], mix.Pix[i+2], mix.Pix[i+3] = g[1].Pix[i], g[2].Pix[i], g[3].Pix[i], 255
		}
		rows = append(rows, [2]*image.RGBA{g[0], mix})
		side := g[0].Rect.Dx()
		width = max(width, 2*side+3*probeGap)
		height += side + probeGap
	}
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(out, out.Rect, image.White, image.Point{}, draw.Src)
	y := probeGap
	for _, r := range rows {
		x := probeGap
		for _, img := range r {
			draw.Draw(out, img.Rect.Add(image.Pt(x, y)), img, image.Point{}, draw.Src)
			x += img.Rect.Dx() + probeGap
		}
		y += r[0].Rect.Dy() + probeGap
	}
	return out, nil
}

// WriteProbe writes the animated probe GIF.
func WriteProbe(w io.Writer) error {
	// the web-safe palette holds all eight pure RGB corners exactly
	pal := color.Palette(palette.WebSafe)
	anim := &gif.GIF{}
	for f := 0; f < probeFrames; f++ {
		img, err := probeFrame(f)
		if err != nil {
			return err
		}
		p := image.NewPaletted(img.Rect, pal)
		draw.Draw(p, p.Rect, img, image.Point{}, draw.Src)
		anim.Image = append(anim.Image, p)
		anim.Delay = append(anim.Delay, 120) // 1.2s, qr-send's default
	}
	return gif.EncodeAll(w, anim)
}

// ProbeResult counts, for one screenshot, the codes read at one module size.
type ProbeResult struct {
	Scale int
	Mono  int // 0 or 1
	RGB   int // 0..3
}

// ReadProbe decodes a screenshot of the probe, trying every DecodeLevel (which
// splits colour channels itself). seen is false if no probe code was found.
func ReadProbe(img image.Image) (res []ProbeResult, seen bool) {
	got := map[string]bool{}
	for level := 0; level < Levels(); level++ {
		for _, s := range DecodeLevel(img, level) {
			got[s] = true
		}
		if level == 0 && len(got) == 0 {
			return nil, false // no probe on this screen; skip the slow ladder
		}
		if len(got) >= 4*len(ProbeScales) {
			break
		}
	}

	// the screenshot may catch either frame, or a tear across both
	for row, sc := range ProbeScales {
		r := ProbeResult{Scale: sc}
		for layer := 0; layer < 4; layer++ {
			for f := 0; f < probeFrames; f++ {
				if !got[probeText(f, row, layer)] {
					continue
				}
				seen = true
				if layer == 0 {
					r.Mono = 1
				} else {
					r.RGB++
				}
				break
			}
		}
		res = append(res, r)
	}
	return res, seen
}
