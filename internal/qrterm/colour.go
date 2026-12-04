package qrterm

import (
	"image"
	"image/draw"
)

// Colour mode stacks three independent QR codes in the red, green and blue
// channels of the same cell: 3x the data per screen. Each layer is an ordinary
// frame, so the wire format doesn't change. Black-and-white codes read
// identically in every channel, so the receiver can split channels safely.

// Layers is how many codes a colour cell holds.
const Layers = 3

// ColourGridImage is GridImage with three consecutive texts per cell.
func ColourGridImage(texts []string, cols, scale int) (*image.RGBA, error) {
	var out *image.RGBA
	for k := 0; k < Layers; k++ {
		var layer []string
		for i := k; i < len(texts); i += Layers {
			layer = append(layer, texts[i])
		}
		if len(layer) == 0 {
			continue // channel stays white
		}
		g, err := GridImage(layer, cols, scale)
		if err != nil {
			return nil, err
		}
		if out == nil { // layer 0 is never smaller than the others
			out = image.NewRGBA(g.Rect)
			for i := range out.Pix {
				out.Pix[i] = 0xff
			}
		}
		for y := 0; y < g.Rect.Dy(); y++ {
			for x := 0; x < g.Rect.Dx(); x++ {
				out.Pix[out.PixOffset(x, y)+k] = g.Pix[g.PixOffset(x, y)]
			}
		}
	}
	if out == nil {
		return GridImage(nil, cols, scale)
	}
	return out, nil
}

func toRGBA(img image.Image) *image.RGBA {
	if m, ok := img.(*image.RGBA); ok {
		return m
	}
	m := image.NewRGBA(img.Bounds())
	draw.Draw(m, m.Rect, img, m.Rect.Min, draw.Src)
	return m
}

// hasColour reports whether enough of the image (1%, sampled) is saturated
// primary/secondary colour to be worth decoding channel by channel. A false
// positive only costs time.
func hasColour(m *image.RGBA) bool {
	hits, total := 0, 0
	for y := m.Rect.Min.Y; y < m.Rect.Max.Y; y += 3 {
		for x := m.Rect.Min.X; x < m.Rect.Max.X; x += 3 {
			p := m.Pix[m.PixOffset(x, y):]
			lo, hi := min(p[0], p[1], p[2]), max(p[0], p[1], p[2])
			if lo < 70 && hi > 185 {
				hits++
			}
			total++
		}
	}
	return hits*100 > total
}

func channel(m *image.RGBA, k int) *image.Gray {
	g := image.NewGray(m.Rect)
	for y := m.Rect.Min.Y; y < m.Rect.Max.Y; y++ {
		src := m.Pix[m.PixOffset(m.Rect.Min.X, y):]
		dst := g.Pix[g.PixOffset(m.Rect.Min.X, y):]
		for x := 0; x < m.Rect.Dx(); x++ {
			dst[x] = src[x*4+k]
		}
	}
	return g
}
