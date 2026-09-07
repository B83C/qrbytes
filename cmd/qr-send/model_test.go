package main

import (
	"testing"

	"qr-clip/internal/wire"
)

func TestDelWord(t *testing.T) {
	cases := [][2]string{
		{"3-9,42", "3-9"},
		{"3-9,42,", "3-9"},
		{"3-9, 42 ", "3-9"},
		{"42", ""},
		{"", ""},
		{"3-9,", ""},
		{"1,2,3", "1,2"},
	}
	for _, c := range cases {
		if got := delWord(c[0]); got != c[1] {
			t.Fatalf("delWord(%q) = %q, want %q", c[0], got, c[1])
		}
	}
}

func TestSanitizeRanges(t *testing.T) {
	// full resume command -> just the ranges after -only
	if got := sanitizeRanges("qr-send <same files> -chunk 256 -only 3-9,42\n"); got != "3-9,42" {
		t.Fatalf("full cmd: got %q", got)
	}
	// bare ranges pass through
	if got := sanitizeRanges("  42, 55-58 ,120 "); got != "42, 55-58 ,120" {
		t.Fatalf("bare: got %q", got)
	}
	sel, err := wire.ParseRanges(sanitizeRanges("qr-send x -only 42,55-58,120"))
	if err != nil || wire.FormatRanges(sel) != "42,55-58,120" {
		t.Fatalf("sel=%v err=%v", sel, err)
	}
}

func TestModelSelectionCyclesOnlyChosenSeqs(t *testing.T) {
	raw := make([]byte, 4000)
	for i := range raw {
		raw[i] = byte(i * 7) // not very compressible
	}
	sel, _ := wire.ParseRanges("2-4,9")
	m := model{comp: raw, mode: wire.ModeText, origLen: len(raw), sel: sel}
	if err := m.rebuild(200); err != nil {
		t.Fatal(err)
	}
	if m.whole != "" {
		t.Skip("payload compressed to one frame")
	}
	if m.dataCount() != 4 {
		t.Fatalf("dataCount = %d, want 4", m.dataCount())
	}
	want := []int{2, 3, 4, 9}
	for i, w := range want {
		if got := m.seqAt(i); got != w {
			t.Fatalf("seqAt(%d) = %d, want %d", i, got, w)
		}
	}

	// walk one full cycle; every page's data code must be one of the selected
	// seqs' Data() output, and the header must always be present.
	m.withHeaderCell = true
	m.perData = 2
	seen := map[string]bool{}
	for m.cycle == 0 {
		texts, first, last := m.screen()
		if len(texts) < 2 || texts[0] != m.st.Header(m.origLen, m.cycle) {
			t.Fatalf("page missing header")
		}
		for i := first; i < last; i++ {
			seen[m.st.Data(m.seqAt(i))] = true
		}
		m.advance()
	}
	for _, s := range want {
		if !seen[m.st.Data(s)] {
			t.Fatalf("seq %d never shown", s)
		}
	}
	if seen[m.st.Data(0)] {
		t.Fatalf("unselected seq 0 was shown")
	}
}
