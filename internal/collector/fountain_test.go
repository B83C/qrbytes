package collector

import (
	"bytes"
	"math/rand"
	"testing"

	"qr-clip/internal/payload"
	"qr-clip/internal/wire"
)

// With a third or more of all frames lost, repair frames must still finish the
// payload, with little overhead and without any particular frame.
func TestFountainSurvivesLoss(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for _, tc := range []struct {
		total int
		loss  float64
	}{{1, 0.5}, {2, 0.5}, {7, 0.3}, {300, 0.3}, {700, 0.5}, {50, 1.0}} {
		raw := make([]byte, tc.total*64-5)
		rng.Read(raw)
		comp := payload.Compress(raw)
		s := wire.NewStream(comp, 64, wire.ModeText)
		c := New()
		offer := func(text string) {
			f, err := wire.Decode(text)
			if err != nil {
				t.Fatal(err)
			}
			c.Offer(f)
		}
		offer(s.Header(len(raw), 0))

		k := s.NumChunks()
		arrived := 0
		for seq := range k { // first pass; loss 1.0 drops all of it
			if rng.Float64() >= tc.loss {
				offer(s.Data(seq))
				arrived++
			}
		}
		repairLoss := tc.loss
		if repairLoss == 1 {
			repairLoss = 0 // a receiver that started late
		}
		for id := uint32(0); !c.Complete(); id++ {
			if id > uint32(5*k+100) {
				t.Fatalf("K=%d: stuck at %d/%d", k, c.Count(), k)
			}
			if rng.Float64() >= repairLoss {
				offer(s.Repair(id))
				arrived++
			}
			if c.Count() > k {
				t.Fatalf("K=%d: count %d overshoots", k, c.Count())
			}
		}
		// blocks fill unevenly under random loss, hence the 5% on top
		if extra := arrived - k; extra > 8*wire.Blocks(k)+k/20 {
			t.Errorf("K=%d: needed %d frames beyond K", k, extra)
		}
		got, err := c.Payload()
		if err != nil || !bytes.Equal(got, raw) {
			t.Fatalf("K=%d: payload wrong: %v", k, err)
		}
	}
}
