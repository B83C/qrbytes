// Command qr-recv screenshots each monitor in a loop, decodes a cycling qr-send
// stream, reassembles it, and copies the result to the clipboard (with a
// desktop notification unless -quiet).
//
// Linux: bind in niri  Mod+Period { spawn "qr-recv"; }
// Windows: run it, or bind to a hotkey.
//
// Stop conditions:
//
//	done     header + every chunk received -> clipboard
//	no-qr    -noqr elapsed with nothing decoded
//	timeout  -timeout elapsed
//	cycles   sender's loop counter reached -cycles, chunks still missing
//	give-up  no new chunk for -give-up
package main

import (
	"context"
	"flag"
	"fmt"
	"image"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"qr-clip/internal/archive"
	"qr-clip/internal/collector"
	"qr-clip/internal/qrterm"
	"qr-clip/internal/screencap"
	"qr-clip/internal/sys"
	"qr-clip/internal/wire"
)

type opts struct {
	noqr     time.Duration
	timeout  time.Duration
	interval time.Duration
	give     time.Duration
	cycles   int
	outputs  []string
	outDir   string // where to extract a -dir stream
}

func main() {
	var o opts
	var outCSV string
	flag.DurationVar(&o.noqr, "noqr", envDur("QR_NOQR", 8*time.Second), "give up this fast if no QR is on screen at all")
	flag.DurationVar(&o.timeout, "timeout", envDur("QR_TIMEOUT", 120*time.Second), "hard cap once a stream is being received")
	flag.DurationVar(&o.interval, "interval", envDur("QR_INTERVAL", 150*time.Millisecond), "screen-grab period")
	flag.DurationVar(&o.give, "give-up", envDur("QR_GIVEUP", 20*time.Second), "fail if no new chunk arrives for this long")
	flag.IntVar(&o.cycles, "cycles", envInt("QR_MAX_CYCLES", 4), "fail once the sender has looped this many times with chunks still missing")
	flag.StringVar(&outCSV, "output", os.Getenv("QR_OUTPUT"), "comma-separated monitor names to grab (default: all)")
	flag.StringVar(&o.outDir, "out", ".", "directory to extract into when the sender used -dir")
	flag.BoolVar(&quietNotify, "quiet", os.Getenv("QR_QUIET") != "", "no desktop notifications (they can overlay a QR on a shared screen)")
	flag.Parse()
	if outCSV != "" {
		o.outputs = strings.Split(outCSV, ",")
	}

	if err := screencap.Available(); err != nil {
		fail(err.Error())
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, o); err != nil {
		fail(err.Error())
	}
}

func run(ctx context.Context, o opts) error {
	logf("scanning · no-qr %s · timeout %s · give-up %s · max %d sender cycles",
		o.noqr, o.timeout, o.give, o.cycles)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	outputs := o.outputs
	if len(outputs) == 0 {
		outputs = screencap.Outputs(ctx)
	}
	logf("screenshotting outputs: %v", outputs)

	// Grabber goroutine: keep the freshest screenshot available so decode (CPU)
	// and capture (I/O) overlap. Each monitor is grabbed separately so small QR
	// codes aren't lost in one huge merged image.
	frames := make(chan image.Image, 1)
	go func() {
		defer close(frames)
		for {
			for _, out := range outputs {
				if ctx.Err() != nil {
					return
				}
				img, err := screencap.Grab(ctx, out)
				if err != nil {
					if ctx.Err() != nil {
						return
					}
					logf("grab %q: %v", out, err)
					continue
				}
				select { // discard a stale unconsumed frame
				case <-frames:
				default:
				}
				select {
				case frames <- img:
				case <-ctx.Done():
					return
				}
			}
			time.Sleep(o.interval)
		}
	}()

	c := collector.New()
	start := time.Now()
	lastProgress := time.Now()
	misses := 0
	notifiedStream := false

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

		var img image.Image
		select {
		case <-ctx.Done():
			return fmt.Errorf("interrupted")
		case img = <-frames:
			if img == nil {
				return fmt.Errorf("screenshot backend stopped")
			}
		}

		// fast pass; only pay for TRY_HARDER once we're clearly stuck
		hard := misses > 8
		got := 0
		for _, text := range qrterm.DecodeAll(img, hard) {
			f, err := wire.Decode(text)
			if err != nil {
				continue
			}
			if c.Offer(f) {
				got++
				logf("+ chunk (%d/%d)%s", c.Count(), c.Total, hdrTag(c))
			}
		}

		if c.HaveHeader() && !notifiedStream {
			notifiedStream = true
			logf("stream %08x — %d chunks, %d bytes", c.StreamID, c.Total, c.OrigLen)
		}

		if c.Complete() {
			return finish(c, o.outDir)
		}

		if got > 0 {
			misses = 0
			lastProgress = time.Now()
		} else {
			misses++
		}
		if c.Locked() {
			// the sender has looped enough and we're still short
			if c.HaveHeader() && c.SenderCycle >= o.cycles {
				return incompleteErr(fmt.Sprintf("sender looped %d× and %d/%d chunks still missing",
					c.SenderCycle, c.Total-c.Count(), c.Total), c)
			}
			// or frames just stopped arriving
			if time.Since(lastProgress) >= o.give {
				return incompleteErr(fmt.Sprintf("no new chunk in %s", o.give), c)
			}
		}
	}
}

func hdrTag(c *collector.Collector) string {
	if c.HaveHeader() {
		return ""
	}
	return " (awaiting header)"
}

func finish(c *collector.Collector, outDir string) error {
	data, err := c.Payload()
	if err != nil {
		return fmt.Errorf("reassembly failed: %w", err)
	}

	if c.Mode == wire.ModeArchive {
		n, err := archive.Unpack(data, outDir)
		if err != nil {
			return fmt.Errorf("extract failed: %w", err)
		}
		abs, _ := filepath.Abs(outDir)
		logf("done — extracted %d files to %s", n, abs)
		notify(fmt.Sprintf("done — %d files extracted to %s", n, abs), "folder", 5000)
		return nil
	}

	if err := sys.Copy(data); err != nil {
		return fmt.Errorf("clipboard write failed: %w", err)
	}
	logf("done — %d bytes copied", len(data))
	notify(fmt.Sprintf("done — %d bytes copied to clipboard", len(data)), "content_paste", 4000)
	return nil
}

func incompleteErr(reason string, c *collector.Collector) error {
	miss := c.Missing()
	const show = 12
	shown := miss
	tail := ""
	if len(miss) > show {
		shown = miss[:show]
		tail = fmt.Sprintf(" …+%d more", len(miss)-show)
	}
	strs := make([]string, len(shown))
	for i, v := range shown {
		strs[i] = fmt.Sprint(v)
	}
	return fmt.Errorf("%s — got %d/%d, missing: %s%s",
		reason, c.Count(), c.Total, strings.Join(strs, " "), tail)
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, "qr-recv:", msg)
	notify(msg, "error", 8000)
	os.Exit(1)
}

func logf(format string, a ...any) { fmt.Fprintf(os.Stderr, "qr-recv: "+format+"\n", a...) }

var quietNotify bool

// notify is sys.Notify unless -quiet.
func notify(body, icon string, ms int) {
	if !quietNotify {
		sys.Notify(body, icon, ms)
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
