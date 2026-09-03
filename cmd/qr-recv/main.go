// Command qr-recv screenshots each monitor in a loop, decodes a cycling qr-send
// stream, reassembles it, and copies the result to the clipboard (or extracts a
// -dir archive). In a terminal it draws a live progress view.
//
// Linux: bind in niri  Mod+Period { spawn "foot" "--app-id=qr-clip" "qr-recv"; }
// Windows: run it, or bind to a hotkey.
//
// Stop conditions:
//
//	done     header + every chunk received -> clipboard / extract
//	no-qr    -noqr elapsed with nothing decoded
//	timeout  -timeout elapsed
//	cycles   sender looped -cycles times SINCE we started, chunks still missing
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
	"qr-clip/internal/notify"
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
	hold     time.Duration
	cycles   int
	outputs  []string
	outDir   string // where to extract a -dir stream
}

func main() {
	var o opts
	var outCSV string
	flag.DurationVar(&o.noqr, "noqr", envDur("QR_NOQR", 8*time.Second), "give up this fast if no QR is on screen at all")
	flag.DurationVar(&o.timeout, "timeout", envDur("QR_TIMEOUT", 240*time.Second), "hard cap once a stream is being received")
	flag.DurationVar(&o.interval, "interval", envDur("QR_INTERVAL", 150*time.Millisecond), "screen-grab period")
	flag.DurationVar(&o.give, "give-up", envDur("QR_GIVEUP", 25*time.Second), "fail if no new chunk arrives for this long")
	flag.DurationVar(&o.hold, "hold", envDur("QR_HOLD", 3*time.Second), "keep the status window up this long after finishing")
	flag.IntVar(&o.cycles, "cycles", envInt("QR_MAX_CYCLES", 8), "fail once the sender has looped this many times with chunks still missing")
	flag.StringVar(&outCSV, "output", os.Getenv("QR_OUTPUT"), "comma-separated monitor names to grab (default: all)")
	flag.StringVar(&o.outDir, "out", ".", "directory to extract into when the sender used -dir")
	flag.BoolVar(&nowrap, "nowrap", false, "don't re-exec in a terminal for the status view (run headless)")
	flag.Parse()
	if outCSV != "" {
		o.outputs = strings.Split(outCSV, ",")
	}

	if err := screencap.Available(); err != nil {
		fail(err.Error())
	}

	// no terminal (niri keybind)? re-exec inside a small one so the status
	// view shows. QR_NOWRAP / -nowrap keeps it headless.
	if os.Getenv("QR_NOWRAP") == "" && !nowrap {
		relaunchInTerminal()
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
	loggedStream := false

	ui := uiActive()
	if ui {
		logQuiet = true
		fmt.Print(uiEnter)
		defer fmt.Print(uiExit)
	}
	extractTo := ""
	// filled in once the header says it's an archive

	for {
		elapsed := time.Since(start)
		if !c.Locked() && elapsed >= o.noqr {
			return done(ctx, ui, o.hold, c, start, extractTo,
				fmt.Errorf("no QR code detected on screen (%s)", o.noqr))
		}
		if elapsed >= o.timeout {
			if c.Locked() {
				return done(ctx, ui, o.hold, c, start, extractTo, incompleteErr("timeout after "+o.timeout.String(), c))
			}
			return done(ctx, ui, o.hold, c, start, extractTo,
				fmt.Errorf("no QR code detected on screen (%s)", o.timeout))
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

		if c.HaveHeader() && !loggedStream {
			loggedStream = true
			logf("stream %08x — %d chunks, %d bytes", c.StreamID, c.Total, c.OrigLen)
			if c.Mode == wire.ModeArchive {
				extractTo, _ = filepath.Abs(o.outDir)
			}
		}

		if ui {
			drawStatus(c, start, extractTo)
		}

		if c.Complete() {
			return done(ctx, ui, o.hold, c, start, extractTo, extract(c, o.outDir))
		}

		if got > 0 {
			misses = 0
			lastProgress = time.Now()
		} else {
			misses++
		}
		if c.Locked() {
			// only bail once the sender has looped past us at least once and
			// then stalled — the grid decoder misses a few codes per grab, so
			// give the cycle a chance to bring the stragglers around.
			if c.HaveHeader() && c.CyclesSeen >= o.cycles {
				return done(ctx, ui, o.hold, c, start, extractTo, incompleteErr(fmt.Sprintf(
					"sender looped %d× and %d/%d chunks still missing", c.CyclesSeen, c.Total-c.Count(), c.Total), c))
			}
			if c.CyclesSeen >= 1 && time.Since(lastProgress) >= o.give {
				return done(ctx, ui, o.hold, c, start, extractTo,
					incompleteErr(fmt.Sprintf("stalled — no new chunk for %s after a full cycle", o.give), c))
			}
		}
	}
}

// done draws the final status line, fires a desktop notification, holds the
// window, and returns err (nil = success).
func done(ctx context.Context, ui bool, hold time.Duration, c *collector.Collector, start time.Time, extractTo string, err error) error {
	if err == nil {
		if c.Mode == wire.ModeArchive {
			notify.Send("qr-clip: received", "extracted to "+extractTo, false)
		} else {
			notify.Send("qr-clip: received", fmt.Sprintf("%d bytes on the clipboard", c.OrigLen), false)
		}
	} else {
		notify.Send("qr-clip: failed", err.Error(), true)
	}

	if ui {
		drawStatus(c, start, extractTo)
		msg := "\x1b[32m✓ done\x1b[0m"
		if err != nil {
			msg = "\x1b[31m✗ " + err.Error() + "\x1b[0m"
		}
		fmt.Print("\n\n  " + msg)
		if hold < 0 { // hold<0 -> wait for a keypress
			var b [1]byte
			os.Stdin.Read(b[:])
		} else {
			select {
			case <-ctx.Done():
			case <-time.After(hold):
			}
		}
	}
	return err
}

func hdrTag(c *collector.Collector) string {
	if c.HaveHeader() {
		return ""
	}
	return " (awaiting header)"
}

// extract reassembles the stream and either copies it or unpacks the archive.
func extract(c *collector.Collector, outDir string) error {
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
		return nil
	}
	if err := sys.Copy(data); err != nil {
		return fmt.Errorf("clipboard write failed: %w", err)
	}
	logf("done — %d bytes copied", len(data))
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
	os.Exit(1)
}

var logQuiet bool // set while the status UI owns the screen
var nowrap bool

func logf(format string, a ...any) {
	if logQuiet {
		return
	}
	fmt.Fprintf(os.Stderr, "qr-recv: "+format+"\n", a...)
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
