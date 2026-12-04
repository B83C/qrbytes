package main

import (
	"context"
	"image"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"qr-clip/internal/qrterm"
)

// hotFor is how long after its last QR hit an output is grabbed exclusively.
const hotFor = 2 * time.Second

// pipeline captures on one goroutine and decodes on several, so a slow decode
// doesn't stop the screen being sampled.
type pipeline struct {
	results chan decoded // closed once every worker has exited
	stuck   atomic.Bool  // set by the consumer: mix in resampled passes

	mu    sync.Mutex
	hot   string // output that last showed a QR
	hotAt time.Time
}

type shot struct {
	img    image.Image
	output string
	level  int
}

type decoded struct {
	output string
	texts  []string
}

func decodeWorkers() int { return min(max(runtime.NumCPU()/2, 2), 6) }

func startPipeline(ctx context.Context, outputs []string, interval time.Duration,
	grab func(context.Context, string) (image.Image, error),
	decode func(string, image.Image, int) []string) *pipeline {

	p := &pipeline{results: make(chan decoded, decodeWorkers())}
	// unbuffered: a frame is only handed over to a free worker, so nothing goes
	// stale in a queue and capture idles when the consumer stops reading
	shots := make(chan shot)

	go func() {
		defer close(shots)
		tick := time.NewTicker(max(interval, time.Millisecond))
		defer tick.Stop()
		frame, rung := 0, 0
		for {
			for _, out := range p.targets(outputs) {
				if ctx.Err() != nil {
					return
				}
				img, err := grab(ctx, out)
				if err != nil {
					if ctx.Err() != nil {
						return
					}
					logf("grab %q: %v", out, err)
					continue
				}
				// when stuck, every other frame takes a resampled pass; the
				// rest stay on the fast path so new codes are picked up at once
				level := 0
				frame++
				if p.stuck.Load() && frame%2 == 0 {
					level = 1 + rung%(qrterm.Levels()-1)
					rung++
				}
				select {
				case shots <- shot{img, out, level}:
				case <-ctx.Done():
					return
				}
			}
			select {
			case <-tick.C:
			case <-ctx.Done():
				return
			}
		}
	}()

	var wg sync.WaitGroup
	for range decodeWorkers() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for s := range shots {
				select {
				case p.results <- decoded{s.output, decode(s.output, s.img, s.level)}:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	go func() {
		wg.Wait()
		close(p.results)
	}()
	return p
}

// hit records that output showed a qr-clip frame.
func (p *pipeline) hit(output string) {
	p.mu.Lock()
	p.hot, p.hotAt = output, time.Now()
	p.mu.Unlock()
}

// targets is the outputs to grab this round: just the hot one while it is
// still producing frames, otherwise all of them.
func (p *pipeline) targets(all []string) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.hotAt.IsZero() && time.Since(p.hotAt) < hotFor {
		return []string{p.hot}
	}
	return all
}
