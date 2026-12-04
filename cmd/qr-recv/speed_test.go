package main

import (
	"testing"
	"time"
)

func TestSpeedSummary(t *testing.T) {
	got := speedSummary(2<<20, 1<<20, 0.5, 10*time.Second)
	if want := "102.4 KB/s (51.2 KB/s compressed) · 2.0 MB in 10s"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestPaceHint(t *testing.T) {
	var fast, slow pace
	for i := range 10 {
		fast.saw(string(rune('a' + i)))
		for range 5 {
			slow.saw(string(rune('a' + i)))
		}
	}
	if fast.hint() == "" || slow.hint() == "" || fast.hint() == slow.hint() {
		t.Fatalf("fast %q slow %q", fast.hint(), slow.hint())
	}
}
