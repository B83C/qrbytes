package main

import (
	"bytes"
	"math/rand"
	"testing"

	"qr-clip/internal/collector"
	"qr-clip/internal/payload"
	"qr-clip/internal/wire"
)

// Drive the sender's real screen sequence into a collector, losing a third of
// the codes and one position permanently.
func TestSenderScreensCompleteDespiteLoss(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	raw := make([]byte, 40_000)
	rng.Read(raw)
	m := model{comp: payload.Compress(raw), origLen: len(raw), withHeaderCell: true, perData: 5}
	if err := m.rebuild(600); err != nil {
		t.Fatal(err)
	}
	c := collector.New()
	for screens := 0; !c.Complete(); screens++ {
		if screens > 3*m.total/m.perData+10 {
			t.Fatalf("stuck at %d/%d after %d screens", c.Count(), m.total, screens)
		}
		texts, _, _ := m.screen()
		for i, text := range texts {
			if i == 2 || rng.Float64() < 0.2 {
				continue
			}
			f, err := wire.Decode(text)
			if err != nil {
				t.Fatal(err)
			}
			c.Offer(f)
		}
		m.advance()
	}
	got, err := c.Payload()
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("payload wrong: %v", err)
	}
}
