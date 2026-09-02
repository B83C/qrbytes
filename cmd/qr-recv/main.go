// Command qr-recv captures the Wayland screen in a loop, decodes a cycling
// qr-send stream, reassembles it, copies the result to the clipboard, and
// notifies via dms.
//
// Bind it in niri:  Mod+Period { spawn "qr-recv"; }
//
// Stop conditions (each ends with a dms notification):
//
//	done     every chunk received      -> wl-copy + "done"
//	no-qr    -noqr elapsed, no frame    -> "no QR code detected"
//	timeout  -timeout elapsed
//	cycles   sender looped -cycles times, chunks still missing
//	stall    -stall grabs with no new chunk
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"qr-clip/internal/collector"
	"qr-clip/internal/qrterm"
	"qr-clip/internal/sys"
	"qr-clip/internal/wire"
	"qr-clip/internal/wlshot"
)

type opts struct {
	noqr     time.Duration
	timeout  time.Duration
	interval time.Duration
	cycles   int
	stall    int
}

func main() {
	var o opts
	flag.DurationVar(&o.noqr, "noqr", envDur("QR_NOQR", 8*time.Second), "give up this fast if no QR is on screen at all")
	flag.DurationVar(&o.timeout, "timeout", envDur("QR_TIMEOUT", 90*time.Second), "hard cap once a stream is being received")
	flag.DurationVar(&o.interval, "interval", envDur("QR_INTERVAL", 350*time.Millisecond), "screen-grab period")
	flag.IntVar(&o.cycles, "cycles", envInt("QR_MAX_CYCLES", 3), "give up after this many sender cycles with chunks missing")
	flag.IntVar(&o.stall, "stall", envInt("QR_STALL", 60), "give up after this many grabs with no new chunk")
	flag.Parse()

	if err := wlshot.Available(); err != nil {
		fail(err.Error())
	}
	if !sys.Have("wl-copy") {
		fail("wl-copy not found (install wl-clipboard)")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, o); err != nil {
		fail(err.Error())
	}
}

func run(ctx context.Context, o opts) error {
	sys.Notify("scanning screen for a QR stream…", "photo_camera", 3000)
	logf("scanning · no-qr %s · timeout %s · max %d cycles", o.noqr, o.timeout, o.cycles)

	c := collector.New()
	start := time.Now()
	stall := 0
	notifiedStream := false

	tick := time.NewTicker(o.interval)
	defer tick.Stop()

	for {
		elapsed := time.Since(start)
		if !c.Locked() && elapsed >= o.noqr {
			return fmt.Errorf("no QR code detected on screen (%s)", o.noqr)
		}
		if elapsed >= o.timeout {
			if c.Locked() {
				return incompleteErr("timeout after "+o.timeout.String(), c)
			}
			return fmt.Errorf("no QR code detected on screen (%s)", o.timeout)
		}

		img, err := wlshot.Grab(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return fmt.Errorf("interrupted")
			}
			logf("grab: %v", err)
			if err := sleep(ctx, o.interval); err != nil {
				return err
			}
			continue
		}

		got := 0
		for _, text := range qrterm.DecodeAll(img) {
			f, err := wire.Decode(text)
			if err != nil {
				continue
			}
			if c.Offer(f) {
				got++
				logf("+ chunk (%d/%d)", c.Count(), c.Total)
			}
		}

		if c.Locked() && !notifiedStream {
			notifiedStream = true
			logf("stream %08x — %d chunks, %d bytes", c.StreamID, c.Total, c.OrigLen)
			sys.Notify(fmt.Sprintf("receiving: %d frames, %d bytes", c.Total, c.OrigLen), "photo_camera", 3000)
		}

		if c.Complete() {
			return finish(c)
		}

		if got > 0 {
			stall = 0
		} else {
			stall++
		}
		if c.Locked() {
			if c.Cycles >= o.cycles {
				return incompleteErr(fmt.Sprintf("incomplete after %d cycles", c.Cycles), c)
			}
			if stall >= o.stall {
				return incompleteErr(fmt.Sprintf("stalled (no new frame in ~%s)", time.Duration(o.stall)*o.interval), c)
			}
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("interrupted")
		case <-tick.C:
		}
	}
}

func finish(c *collector.Collector) error {
	data, err := c.Payload()
	if err != nil {
		return fmt.Errorf("reassembly failed: %w", err)
	}
	if err := sys.Copy(data); err != nil {
		return fmt.Errorf("wl-copy failed: %w", err)
	}
	logf("done — %d bytes copied", len(data))
	sys.Notify(fmt.Sprintf("done — %d bytes copied to clipboard", len(data)), "content_paste", 4000)
	return nil
}

func incompleteErr(reason string, c *collector.Collector) error {
	miss := c.Missing()
	strs := make([]string, len(miss))
	for i, v := range miss {
		strs[i] = fmt.Sprint(v)
	}
	return fmt.Errorf("%s — got %d/%d, missing: %s", reason, c.Count(), c.Total, strings.Join(strs, " "))
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, "qr-recv:", msg)
	sys.Notify(msg, "error", 8000)
	os.Exit(1)
}

func logf(format string, a ...any) { fmt.Fprintf(os.Stderr, "qr-recv: "+format+"\n", a...) }

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return fmt.Errorf("interrupted")
	case <-t.C:
		return nil
	}
}

func envDur(key string, def time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
		// bare number => seconds
		if d, err := time.ParseDuration(v + "s"); err == nil {
			return d
		}
	}
	return def
}

func envInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		var n int
		if _, err := fmt.Sscan(v, &n); err == nil {
			return n
		}
	}
	return def
}
