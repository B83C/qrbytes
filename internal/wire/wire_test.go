package wire

import (
	"bytes"
	"crypto/rand"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	for _, n := range []int{0, 1, 699, 700, 701, 5000, 20000} {
		payload := make([]byte, n)
		rand.Read(payload)
		id := StreamID(payload)
		total := NumChunks(len(payload))

		chunks := map[int][]byte{}
		// header
		hf, err := Decode(EncodeHeader(Header{id, total, n}))
		if err != nil || hf.H == nil {
			t.Fatalf("n=%d header decode: %v", n, err)
		}
		if hf.H.StreamID != id || hf.H.TotalChunks != total || hf.H.OrigLen != n {
			t.Fatalf("n=%d header mismatch: %+v", n, hf.H)
		}
		// data
		for seq := 0; seq < total; seq++ {
			df, err := Decode(EncodeData(id, seq, payload))
			if err != nil || df.D == nil {
				t.Fatalf("n=%d seq=%d decode: %v", n, seq, err)
			}
			if df.D.StreamID != id || df.D.Seq != seq || df.D.TotalChunks != total {
				t.Fatalf("n=%d seq=%d meta mismatch: %+v", n, seq, df.D)
			}
			chunks[seq] = append([]byte(nil), df.D.Chunk...)
		}
		got, missing := Reassemble(chunks, total)
		if len(missing) != 0 {
			t.Fatalf("n=%d missing %v", n, missing)
		}
		if !bytes.Equal(got, payload) {
			t.Fatalf("n=%d payload mismatch (%d vs %d)", n, len(got), len(payload))
		}
	}
}

func TestDecodeRejectsGarbage(t *testing.T) {
	for _, s := range []string{"", "hello", "!!!!", "aGVsbG8="} {
		if _, err := Decode(s); err == nil {
			t.Fatalf("expected error for %q", s)
		}
	}
}

func TestReassembleMissing(t *testing.T) {
	_, missing := Reassemble(map[int][]byte{0: {1}, 2: {3}}, 4)
	if len(missing) != 2 || missing[0] != 1 || missing[1] != 3 {
		t.Fatalf("got %v", missing)
	}
}
