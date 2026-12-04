package collector

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"qr-clip/internal/payload"
	"qr-clip/internal/wire"
)

func TestSaveLoadResume(t *testing.T) {
	dir := t.TempDir()

	raw := make([]byte, 6000)
	rand.Read(raw)
	comp := payload.Compress(raw)
	st := wire.NewStream(comp, 256, wire.ModeText)
	total := st.NumChunks()

	// run 1: header + all data except {2,3,9,total-1}
	c1 := New()
	c1.Offer(mustDecode(t, st.Header(len(raw), 0)))
	drop := map[int]bool{2: true, 3: true, 9: true, total - 1: true}
	for i := 0; i < total; i++ {
		if !drop[i] {
			c1.Offer(mustDecode(t, st.Data(i)))
		}
	}
	if c1.Complete() {
		t.Fatal("run1 should be incomplete")
	}
	if err := c1.Save(dir); err != nil {
		t.Fatal(err)
	}

	// run 2: fresh collector, resume on lock, then feed just the missing frames
	c2 := New()
	c2.OnLock(func(id uint32) {
		if n := LoadInto(c2, dir, id); n != total-len(drop) {
			t.Fatalf("resumed %d, want %d", n, total-len(drop))
		}
	})
	c2.Offer(mustDecode(t, st.Header(len(raw), 1))) // triggers lock -> resume
	for i := range drop {
		c2.Offer(mustDecode(t, st.Data(i)))
	}
	if !c2.Complete() {
		t.Fatalf("run2 incomplete: %d/%d", c2.Count(), c2.Total)
	}
	got, err := c2.Payload()
	if err != nil || string(got) != string(raw) {
		t.Fatalf("payload err=%v match=%v", err, string(got) == string(raw))
	}
}

func TestLoadIntoRejectsChunkSizeMismatch(t *testing.T) {
	dir := t.TempDir()
	raw := make([]byte, 6000)
	rand.Read(raw)
	comp := payload.Compress(raw)

	a := wire.NewStream(comp, 256, wire.ModeText)
	c1 := New()
	c1.Offer(mustDecode(t, a.Header(len(raw), 0)))
	c1.Offer(mustDecode(t, a.Data(0)))
	c1.Save(dir)

	// same payload, different chunk size -> different total -> no merge
	b := wire.NewStream(comp, 1024, wire.ModeText)
	c2 := New()
	c2.OnLock(func(id uint32) {
		if n := LoadInto(c2, dir, id); n != 0 {
			t.Fatalf("merged %d chunks despite chunk-size mismatch", n)
		}
	})
	c2.Offer(mustDecode(t, b.Header(len(raw), 0)))
}

func mustDecode(t *testing.T, frame string) wire.Frame {
	t.Helper()
	f, err := wire.Decode(frame)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestStateDirUsesTemporaryDirectory(t *testing.T) {
	dir, err := StateDir()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(os.TempDir(), fmt.Sprintf("qr-clip-%d", os.Getuid()))
	if dir != want {
		t.Fatalf("StateDir = %q, want %q", dir, want)
	}
}
