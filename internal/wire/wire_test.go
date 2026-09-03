package wire

import (
	"bytes"
	"crypto/rand"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	for _, cs := range []int{80, DefaultChunkSize, 400} {
		for _, n := range []int{0, 1, cs - 1, cs, cs + 1, 5000, 20000} {
			comp := make([]byte, n)
			rand.Read(comp)
			s := NewStream(comp, cs, 0)
			total := s.NumChunks()

			hf, err := Decode(s.Header(n*2, 0))
			if err != nil || hf.H == nil {
				t.Fatalf("cs=%d n=%d header decode: %v", cs, n, err)
			}
			if hf.H.StreamID != s.ID || hf.H.TotalChunks != total || hf.H.OrigLen != n*2 || hf.H.CompLen != n {
				t.Fatalf("cs=%d n=%d header mismatch: %+v", cs, n, hf.H)
			}

			chunks := map[int][]byte{}
			for seq := 0; seq < total; seq++ {
				df, err := Decode(s.Data(seq))
				if err != nil || df.D == nil {
					t.Fatalf("cs=%d n=%d seq=%d decode: %v", cs, n, seq, err)
				}
				if df.D.StreamID != s.ID || df.D.Seq != seq || df.D.TotalChunks != total {
					t.Fatalf("cs=%d n=%d seq=%d meta mismatch: %+v", cs, n, seq, df.D)
				}
				chunks[seq] = append([]byte(nil), df.D.Chunk...)
			}
			got, missing := Reassemble(chunks, total)
			if len(missing) != 0 {
				t.Fatalf("cs=%d n=%d missing %v", cs, n, missing)
			}
			got = got[:hf.H.CompLen]
			if !bytes.Equal(got, comp) {
				t.Fatalf("cs=%d n=%d payload mismatch (%d vs %d)", cs, n, len(got), len(comp))
			}
		}
	}
}

func TestUniformFrameSize(t *testing.T) {
	comp := make([]byte, 4000)
	rand.Read(comp)
	s := NewStream(comp, 200, 0)
	want := len(s.Data(0))
	if got := len(s.Header(1234, 0)); got != want {
		t.Fatalf("header text len %d, data text len %d — must match to avoid zoom", got, want)
	}
	for seq := 0; seq < s.NumChunks(); seq++ {
		if got := len(s.Data(seq)); got != want {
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

func TestWholeRoundTrip(t *testing.T) {
	for _, n := range []int{0, 10, 500, WholeMax, WholeMax + 1} {
		comp := make([]byte, n)
		rand.Read(comp)
		text, ok := EncodeWhole(comp, n*2, ModeArchive)
		if n <= WholeMax {
			if !ok {
				t.Fatalf("n=%d: EncodeWhole said too big", n)
			}
			f, err := Decode(text)
			if err != nil || f.W == nil {
				t.Fatalf("n=%d decode: %v", n, err)
			}
			if f.W.OrigLen != n*2 || f.W.Mode != ModeArchive || f.W.StreamID != StreamID(comp) {
				t.Fatalf("n=%d meta: %+v", n, f.W)
			}
			if !bytes.Equal(f.W.Comp, comp) {
				t.Fatalf("n=%d comp mismatch", n)
			}
		} else if ok {
			t.Fatalf("n=%d: should not fit one QR", n)
		}
	}
}
