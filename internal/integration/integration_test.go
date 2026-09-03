package integration

import (
	"bytes"
	"crypto/rand"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	qrgen "github.com/skip2/go-qrcode"

	"qr-clip/internal/archive"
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
	s := wire.NewStream(payload.Compress(raw), 0, 0)
	total := s.NumChunks()
	texts := []string{s.Header(len(raw), 0)}
	for seq := 0; seq < total; seq++ {
		texts = append(texts, s.Data(seq))
	}
	return s.ID, total, texts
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
			for _, got := range qrterm.DecodeAll(scr, false) {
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

// several frame QRs tiled on one screenshot — the grid path
func TestScreenPipelineGrid(t *testing.T) {
	raw := make([]byte, 5000)
	rand.Read(raw)
	_, total, texts := buildFrames(raw)

	const per = 6 // 1 header + 5 data per screen, like `qr-send -per 6 -cols 3`
	c := collector.New()
	screens := 0
	for base := 1; base < len(texts) && !c.Complete(); base += per - 1 {
		cells := []string{texts[0]} // header
		for i := base; i < base+per-1 && i < len(texts); i++ {
			cells = append(cells, texts[i])
		}
		scr := tileGrid(t, cells, 3, 360)
		hits := 0
		for _, got := range qrterm.DecodeAll(scr, false) {
			if f, err := wire.Decode(got); err == nil {
				if c.Offer(f) {
					hits++
				}
			}
		}
		screens++
		if hits == 0 {
			t.Fatalf("screen %d: decoded nothing from a %d-cell grid", screens, len(cells))
		}
	}
	if !c.Complete() {
		t.Fatalf("incomplete after %d screens: %d/%d, missing %v", screens, c.Count(), total, c.Missing())
	}
	out, err := c.Payload()
	if err != nil || !bytes.Equal(out, raw) {
		t.Fatalf("err=%v match=%v", err, err == nil && bytes.Equal(out, raw))
	}
	t.Logf("%d chunks reassembled in %d screens (~%d QR/screen)", total, screens, per)
}

// tileGrid lays out cell QRs in a cols-wide grid on a white canvas.
func tileGrid(t *testing.T, cells []string, cols, px int) image.Image {
	t.Helper()
	imgs := make([]image.Image, len(cells))
	for i, txt := range cells {
		q, err := qrgen.New(txt, qrgen.Medium)
		if err != nil {
			t.Fatal(err)
		}
		imgs[i] = q.Image(px)
	}
	rows := (len(cells) + cols - 1) / cols
	gap := 40
	W := cols*px + (cols+1)*gap
	H := rows*px + (rows+1)*gap
	canvas := image.NewRGBA(image.Rect(0, 0, W, H))
	for y := 0; y < H; y++ {
		for x := 0; x < W; x++ {
			canvas.Set(x, y, color.White)
		}
	}
	for i, im := range imgs {
		ox := gap + (i%cols)*(px+gap)
		oy := gap + (i/cols)*(px+gap)
		for y := 0; y < px; y++ {
			for x := 0; x < px; x++ {
				canvas.Set(ox+x, oy+y, im.At(x, y))
			}
		}
	}
	return canvas
}

func TestScreenPipelineTrailingNewlineAndUnicode(t *testing.T) {
	raw := []byte("first line\nsecond line\n日本語 テスト 🎌\n")
	_, _, texts := buildFrames(raw)
	c := collector.New()
	for _, txt := range texts {
		scr := onScreen(renderFrame(t, txt, 600), 1280, 800, 40, 40)
		for _, got := range qrterm.DecodeAll(scr, false) {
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

func TestFolderPipeline(t *testing.T) {
	// build a small tree
	srcDir := t.TempDir()
	files := map[string]string{
		"main.go":        "package main\nfunc main() {}\n",
		"pkg/util.go":    "package pkg\n// " + string(make([]byte, 400)),
		"README.md":      "# proj 日本語 🎌\n",
		"pkg/data/x.txt": "hello world\n",
	}
	for name, body := range files {
		p := filepath.Join(srcDir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	tarball, err := archive.Pack(srcDir)
	if err != nil {
		t.Fatal(err)
	}
	s := wire.NewStream(payload.Compress(tarball), 0, wire.ModeArchive)
	total := s.NumChunks()
	t.Logf("%d files -> %d B tar -> %d chunks", len(files), len(tarball), total)

	c := collector.New()
	texts := []string{s.Header(len(tarball), 0)}
	for seq := 0; seq < total; seq++ {
		texts = append(texts, s.Data(seq))
	}
	for _, txt := range texts {
		scr := onScreen(renderFrame(t, txt, 500), 1600, 1000, 30, 30)
		for _, got := range qrterm.DecodeAll(scr, false) {
			f, _ := wire.Decode(got)
			c.Offer(f)
		}
	}
	if !c.Complete() || c.Mode != wire.ModeArchive {
		t.Fatalf("incomplete=%v mode=%d missing=%v", !c.Complete(), c.Mode, c.Missing())
	}
	data, err := c.Payload()
	if err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	n, err := archive.Unpack(data, dst)
	if err != nil {
		t.Fatal(err)
	}
	if n != len(files) {
		t.Fatalf("extracted %d files, want %d", n, len(files))
	}
	base := filepath.Base(srcDir)
	for name, body := range files {
		got, err := os.ReadFile(filepath.Join(dst, base, name))
		if err != nil || string(got) != body {
			t.Fatalf("%s: err=%v match=%v", name, err, err == nil && string(got) == body)
		}
	}
}

func TestWholePipeline(t *testing.T) {
	raw := []byte("https://example.com/very/long?url=with&some=params\nplus a second line 日本語 🎌\n")
	comp := payload.Compress(raw)
	text, ok := wire.EncodeWhole(comp, len(raw), wire.ModeText)
	if !ok {
		t.Fatal("payload should fit one QR")
	}
	// render as the gui would (one QR), simulate a screenshot, decode
	img, err := qrterm.GridImage([]string{text}, 1, 4)
	if err != nil {
		t.Fatal(err)
	}
	scr := onScreen(img, 1400, 1000, 60, 60)
	c := collector.New()
	for _, got := range qrterm.DecodeAll(scr, false) {
		if f, e := wire.Decode(got); e == nil {
			c.Offer(f)
		}
	}
	if !c.Complete() {
		t.Fatal("one screenshot should complete a whole-payload transfer")
	}
	out, err := c.Payload()
	if err != nil || !bytes.Equal(out, raw) {
		t.Fatalf("err=%v match=%v", err, err == nil && bytes.Equal(out, raw))
	}
}
