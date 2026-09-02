package integration

import (
	"bytes"
	"crypto/rand"
	"image"
	"image/color"
	"testing"

	qrgen "github.com/skip2/go-qrcode"

	"qr-clip/internal/collector"
	"qr-clip/internal/payload"
	"qr-clip/internal/qrterm"
	"qr-clip/internal/wire"
)

// renderFrame makes a raster QR the way a screenshot would see it.
func renderFrame(t *testing.T, text string, px int) image.Image {
	t.Helper()
	q, err := qrgen.New(text, qrgen.Medium)
	if err != nil {
		t.Fatal(err)
	}
	return q.Image(px)
}

// place a frame onto a big white "screen" at an offset
func onScreen(frame image.Image, w, h, ox, oy int) image.Image {
	canvas := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			canvas.Set(x, y, color.White)
		}
	}
	b := frame.Bounds()
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			canvas.Set(ox+x, oy+y, frame.At(x, y))
		}
	}
	return canvas
}

func buildFrames(raw []byte) (uint32, int, []string) {
	comp := payload.Compress(raw)
	id := wire.StreamID(comp)
	total := wire.NumChunks(len(comp))
	texts := []string{wire.EncodeHeader(wire.Header{StreamID: id, TotalChunks: total, OrigLen: len(raw)})}
	for seq := 0; seq < total; seq++ {
		texts = append(texts, wire.EncodeData(id, seq, comp))
	}
	return id, total, texts
}

func TestScreenPipeline(t *testing.T) {
	raw := make([]byte, 6000)
	rand.Read(raw)
	_, total, texts := buildFrames(raw)
	t.Logf("%d bytes -> %d data frames", len(raw), total)

	c := collector.New()
	// simulate the receiver grabbing the screen while the sender cycles: each
	// "grab" sees one frame full-screen. Do two full passes.
	for pass := 0; pass < 2 && !c.Complete(); pass++ {
		for _, txt := range texts {
			scr := onScreen(renderFrame(t, txt, 700), 1920, 1080, 300, 120)
			for _, got := range qrterm.DecodeAll(scr) {
				f, err := wire.Decode(got)
				if err != nil {
					t.Fatalf("decoded QR is not a frame: %v", err)
				}
				c.Offer(f)
			}
		}
	}

	if !c.Complete() {
		t.Fatalf("incomplete: %d/%d, missing %v", c.Count(), total, c.Missing())
	}
	out, err := c.Payload()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, raw) {
		t.Fatal("payload mismatch")
	}
}

func TestScreenPipelineTrailingNewlineAndUnicode(t *testing.T) {
	raw := []byte("first line\nsecond line\n日本語 テスト 🎌\n")
	_, _, texts := buildFrames(raw)
	c := collector.New()
	for _, txt := range texts {
		scr := onScreen(renderFrame(t, txt, 600), 1280, 800, 40, 40)
		for _, got := range qrterm.DecodeAll(scr) {
			f, _ := wire.Decode(got)
			c.Offer(f)
		}
	}
	out, err := c.Payload()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, raw) {
		t.Fatalf("mismatch:\n%q\n%q", raw, out)
	}
}
