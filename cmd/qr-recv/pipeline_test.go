package main

import (
	"context"
	"image"
	"sync/atomic"
	"testing"
	"time"
)

func TestPipelineDecodesConcurrently(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var running, peak atomic.Int32
	grab := func(context.Context, string) (image.Image, error) {
		return image.NewGray(image.Rect(0, 0, 1, 1)), nil
	}
	decode := func(string, image.Image, int) []string {
		n := running.Add(1)
		for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
		}
		time.Sleep(30 * time.Millisecond)
		running.Add(-1)
		return []string{"x"}
	}
	p := startPipeline(ctx, []string{"a", "b"}, time.Millisecond, grab, decode)
	for range 10 {
		<-p.results
	}
	if peak.Load() < 2 {
		t.Fatalf("peak concurrent decodes = %d, want at least 2", peak.Load())
	}
	p.hit("b")
	if got := p.targets([]string{"a", "b"}); len(got) != 1 || got[0] != "b" {
		t.Fatalf("targets after hit = %v", got)
	}

	cancel()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case _, ok := <-p.results:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("results not closed after cancel")
		}
	}
}
