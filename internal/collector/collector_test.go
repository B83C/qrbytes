package collector

import (
	"bytes"
	"crypto/rand"
	"testing"

	"qr-clip/internal/payload"
	"qr-clip/internal/wire"
)

func frames(t *testing.T, raw []byte) (uint32, int, []wire.Frame) {
	t.Helper()
	comp := payload.Compress(raw)
	id := wire.StreamID(comp)
	total := wire.NumChunks(len(comp))
	var fs []wire.Frame
	hf, _ := wire.Decode(wire.EncodeHeader(wire.Header{StreamID: id, TotalChunks: total, OrigLen: len(raw), CompLen: len(comp)}))
	fs = append(fs, hf)
	for seq := 0; seq < total; seq++ {
		df, _ := wire.Decode(wire.EncodeData(id, seq, comp))
		fs = append(fs, df)
	}
	return id, total, fs
}

func TestHappyPath(t *testing.T) {
	raw := make([]byte, 4000)
	rand.Read(raw)
	_, total, fs := frames(t, raw)

	c := New()
	for _, f := range fs {
		c.Offer(f)
	}
	if !c.Complete() {
		t.Fatalf("not complete, count=%d/%d", c.Count(), total)
	}
	got, err := c.Payload()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, raw) {
		t.Fatal("payload mismatch")
	}
}

func TestCycleCounting(t *testing.T) {
	raw := make([]byte, 3000)
	rand.Read(raw)
	_, _, fs := frames(t, raw)
	data := fs[1:] // drop header

	c := New()
	c.Offer(fs[0])
	// three full passes of data frames
	for pass := 0; pass < 3; pass++ {
		for _, f := range data {
			c.Offer(f)
		}
	}
	if c.Cycles != 2 { // wrap happens between passes: 3 passes => 2 wraps
		t.Fatalf("cycles=%d want 2", c.Cycles)
	}
}

func TestMissingChunk(t *testing.T) {
	raw := make([]byte, 5000)
	rand.Read(raw)
	_, total, fs := frames(t, raw)
	if total < 3 {
		t.Skip("need >=3 chunks")
	}
	c := New()
	for i, f := range fs {
		if i == 3 { // skip one data frame
			continue
		}
		c.Offer(f)
	}
	if c.Complete() {
		t.Fatal("should be incomplete")
	}
	miss := c.Missing()
	if len(miss) != 1 {
		t.Fatalf("missing=%v", miss)
	}
	if _, err := c.Payload(); err == nil {
		t.Fatal("expected error")
	}
}

func TestIgnoresOtherStream(t *testing.T) {
	a := make([]byte, 2000)
	b := make([]byte, 2000)
	rand.Read(a)
	rand.Read(b)
	_, _, fa := frames(t, a)
	_, _, fb := frames(t, b)

	c := New()
	c.Offer(fa[0])
	for _, f := range fb[1:] { // wrong stream's data
		c.Offer(f)
	}
	if c.Count() != 0 {
		t.Fatalf("stored %d chunks from wrong stream", c.Count())
	}
	for _, f := range fa[1:] {
		c.Offer(f)
	}
	got, err := c.Payload()
	if err != nil || !bytes.Equal(got, a) {
		t.Fatalf("err=%v match=%v", err, bytes.Equal(got, a))
	}
}
