package wire

import (
	"bytes"
	"crypto/rand"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	for _, n := range []int{0, 1, ChunkSize - 1, ChunkSize, ChunkSize + 1, 5000, 20000} {
		payload := make([]byte, n)
		rand.Read(payload)
		id := StreamID(payload)
		total := NumChunks(len(payload))

		hf, err := Decode(EncodeHeader(Header{id, total, n, len(payload)}))
		if err != nil || hf.H == nil {
			t.Fatalf("n=%d header decode: %v", n, err)
		}
		if hf.H.StreamID != id || hf.H.TotalChunks != total || hf.H.OrigLen != n || hf.H.CompLen != len(payload) {
			t.Fatalf("n=%d header mismatch: %+v", n, hf.H)
		}

		chunks := map[int][]byte{}
		for seq := 0; seq < total; seq++ {
			df, err := Decode(EncodeData(id, seq, payload))
			if err != nil || df.D == nil {
				t.Fatalf("n=%d seq=%d decode: %v", n, seq, err)
			}
			if df.D.StreamID != id || df.D.Seq != seq || df.D.TotalChunks != total {
				t.Fatalf("n=%d seq=%d meta mismatch: %+v", n, seq, df.D)
			}
			if len(df.D.Chunk) != ChunkSize {
				t.Fatalf("n=%d seq=%d chunk len %d want %d", n, seq, len(df.D.Chunk), ChunkSize)
			}
			chunks[seq] = append([]byte(nil), df.D.Chunk...)
		}
		got, missing := Reassemble(chunks, total)
		if len(missing) != 0 {
			t.Fatalf("n=%d missing %v", n, missing)
		}
		got = got[:hf.H.CompLen]
		if !bytes.Equal(got, payload) {
			t.Fatalf("n=%d payload mismatch (%d vs %d)", n, len(got), len(payload))
		}
	}
}

func TestUniformFrameSize(t *testing.T) {
	p := make([]byte, 4000)
	rand.Read(p)
	id := StreamID(p)
	want := len(EncodeData(id, 0, p))
	if got := len(EncodeHeader(Header{id, NumChunks(len(p)), len(p), len(p)})); got != want {
		t.Fatalf("header text len %d, data text len %d — must match to avoid zoom", got, want)
	}
	for seq := 0; seq < NumChunks(len(p)); seq++ {
		if got := len(EncodeData(id, seq, p)); got != want {
			t.Fatalf("seq %d text len %d want %d", seq, got, want)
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
