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
	s := wire.NewStream(payload.Compress(raw), 0, 0)
	total := s.NumChunks()
	var fs []wire.Frame
	hf, _ := wire.Decode(s.Header(len(raw), 0))
	fs = append(fs, hf)
	for seq := 0; seq < total; seq++ {
		df, _ := wire.Decode(s.Data(seq))
		fs = append(fs, df)
	}
	return s.ID, total, fs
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

func TestSenderCycleFromHeader(t *testing.T) {
	s := wire.NewStream(payload.Compress(make([]byte, 3000)), 0, 0)
	c := New()
	for cyc := 0; cyc <= 5; cyc++ {
		f, _ := wire.Decode(s.Header(3000, cyc))
		c.Offer(f)
	}
	if c.SenderCycle != 5 {
		t.Fatalf("SenderCycle=%d want 5", c.SenderCycle)
	}
	// an out-of-order stale header must not lower it
	f, _ := wire.Decode(s.Header(3000, 2))
	c.Offer(f)
	if c.SenderCycle != 5 {
		t.Fatalf("SenderCycle regressed to %d", c.SenderCycle)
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
