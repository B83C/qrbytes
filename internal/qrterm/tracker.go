package qrterm

import (
	"image"
	"math"
	"runtime"
	"sync"

	"github.com/makiuchi-d/gozxing"
	qrdec "github.com/makiuchi-d/gozxing/qrcode"
)

// Tracker remembers where codes were found and next time decodes just those
// squares, in parallel, instead of searching the whole screenshot. A sender's
// codes stay put between frames, so this is several times faster and reads
// large small-module codes the whole-screen search misses. Safe for concurrent
// use; keys separate the monitors.
type Tracker struct {
	mu    sync.Mutex
	spots map[string][]image.Rectangle
	count map[string]int
}

const (
	rescanEvery = 8  // full search this often, to find codes not yet tracked
	maxSpots    = 64 // more than a screen of codes; beyond it, start over
)

// NewTracker returns an empty Tracker.
func NewTracker() *Tracker {
	return &Tracker{spots: map[string][]image.Rectangle{}, count: map[string]int{}}
}

// Decode is DecodeLevel with tracking.
func (t *Tracker) Decode(key string, img image.Image, level int) []string {
	t.mu.Lock()
	spots := append([]image.Rectangle(nil), t.spots[key]...)
	t.count[key]++
	rescan := t.count[key]%rescanEvery == 0
	t.mu.Unlock()

	m := toRGBA(img)
	var texts []string
	if level == 0 && len(spots) > 0 {
		var complete bool
		texts, complete = decodeSpots(m, spots)
		if complete && !rescan {
			return texts
		}
		// a whole-screen search is only needed if a spot went unread (moved,
		// re-laid out) or it is time to look for new codes
	}

	found := findLevel(m, level)
	t.learn(key, found)
	seen := map[string]bool{}
	for _, s := range texts {
		seen[s] = true
	}
	for _, f := range found {
		if !seen[f.text] {
			seen[f.text] = true
			texts = append(texts, f.text)
		}
	}
	return texts
}

// learn records where codes were found, replacing any spot they overlap.
func (t *Tracker) learn(key string, found []located) {
	t.mu.Lock()
	defer t.mu.Unlock()
	spots := t.spots[key]
	for _, f := range found {
		if f.at.Empty() {
			continue
		}
		kept := spots[:0:0]
		for _, s := range spots {
			// crops include margin, so neighbours overlap a little; only drop a
			// spot whose centre falls inside the new one
			c := s.Min.Add(s.Max).Div(2)
			if !c.In(f.at) {
				kept = append(kept, s)
			}
		}
		spots = append(kept, f.at)
	}
	if len(spots) > maxSpots {
		spots = nil
	}
	t.spots[key] = spots
}

// decodeSpots reads every spot (each channel, if coloured) across all cores.
// complete means every spot gave something.
func decodeSpots(m *image.RGBA, spots []image.Rectangle) (texts []string, complete bool) {
	planes := []image.Image{m}
	if hasColour(m) {
		planes = []image.Image{channel(m, 0), channel(m, 1), channel(m, 2)}
	}
	res := make([]string, len(spots)*len(planes))
	slots := make(chan struct{}, runtime.NumCPU())
	var wg sync.WaitGroup
	for i, r := range spots {
		for k, p := range planes {
			wg.Add(1)
			slots <- struct{}{}
			go func() {
				defer wg.Done()
				defer func() { <-slots }()
				sub := p.(interface {
					SubImage(image.Rectangle) image.Image
				}).SubImage(r)
				res[i*len(planes)+k] = decodePure(sub)
			}()
		}
	}
	wg.Wait()
	complete = true
	seen := map[string]bool{}
	for i := range spots {
		got := false
		for _, s := range res[i*len(planes) : (i+1)*len(planes)] {
			if s != "" {
				got = true
				if !seen[s] {
					seen[s] = true
					texts = append(texts, s)
				}
			}
		}
		complete = complete && got
	}
	return texts, complete
}

// decodePure reads an image holding one upright code and white margin.
func decodePure(img image.Image) string {
	if img.Bounds().Empty() {
		return ""
	}
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return ""
	}
	h := decodeHints(false)
	h[gozxing.DecodeHintType_PURE_BARCODE] = true
	r, err := qrdec.NewQRCodeReader().Decode(bmp, h)
	if err != nil {
		return ""
	}
	return latin1Raw(r.GetText())
}

type located struct {
	text string
	at   image.Rectangle // crop around the code; empty if unknown
}

// spotOf works out the crop for a decoded code from its finder pattern centres
// (bottom-left, top-left, top-right), in the coordinates of the unscaled image.
// Skewed or rotated codes get no spot.
func spotOf(r *gozxing.Result, scale float64) image.Rectangle {
	p := r.GetResultPoints()
	if len(p) < 3 {
		return image.Rectangle{}
	}
	x, y := p[1].GetX(), p[1].GetY()
	across, down := p[2].GetX()-x, p[0].GetY()-y
	if across <= 0 || math.Abs(across-down) > across/50 || math.Abs(p[2].GetY()-y) > across/50 {
		return image.Rectangle{}
	}
	n, err := Modules(latin1Raw(r.GetText())) // includes the quiet border
	if err != nil {
		return image.Rectangle{}
	}
	dim := float64(n - 2*quiet)
	mod := across / (dim - 7) // finder centres sit 3.5 modules in
	// 4 modules of margin: inside the quiet zone, short of any neighbour
	lo := func(v float64) int { return int(math.Floor((v - 7.5*mod) / scale)) }
	hi := func(v float64) int { return int(math.Ceil((v + (dim-3.5+4)*mod) / scale)) }
	return image.Rect(lo(x), lo(y), hi(x), hi(y))
}
