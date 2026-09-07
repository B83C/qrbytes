// Command qr-recv screenshots each monitor in a loop, decodes a cycling qr-send
// stream, reassembles it, and copies the result to the clipboard (or extracts a
// -dir archive).
//
// Progress: a transient desktop notification (top corner, updated in place,
// expires on its own). Run it in a terminal, or pass -wrap, for the full
// bar + per-chunk minimap view instead.
//
// Linux: bind in niri  Mod+Period { spawn "qr-recv"; }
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
	"qr-clip/internal/singleton"
	"qr-clip/internal/sys"
	"qr-clip/internal/wire"
	"qr-clip/internal/xwin"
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
	flag.DurationVar(&o.noqr, "noqr", envDur("QR_NOQR", 12*time.Second), "give up this fast if no QR is on screen at all")
	flag.DurationVar(&o.timeout, "timeout", envDur("QR_TIMEOUT", 240*time.Second), "hard cap once a stream is being received")
	flag.DurationVar(&o.interval, "interval", envDur("QR_INTERVAL", 150*time.Millisecond), "screen-grab period")
	flag.DurationVar(&o.give, "give-up", envDur("QR_GIVEUP", 25*time.Second), "fail if no new chunk arrives for this long")
	flag.DurationVar(&o.hold, "hold", envDur("QR_HOLD", 3*time.Second), "keep the status window up this long after finishing")
	flag.IntVar(&o.cycles, "cycles", envInt("QR_MAX_CYCLES", 8), "fail once the sender has looped this many times with chunks still missing")
	flag.StringVar(&outCSV, "output", os.Getenv("QR_OUTPUT"), "comma-separated monitor names to grab (default: all)")
	flag.StringVar(&o.outDir, "out", ".", "directory to extract into when the sender used -dir")
	flag.BoolVar(&wrap, "wrap", false, "re-exec in a small terminal for the full status view (default: a transient notification)")
	flag.BoolVar(&barFlag, "bar", false, "also draw a thin progress line at the top of the screen (X11; some compositors mismanage it)")
	flag.BoolVar(&nowrap, "nowrap", false, "deprecated no-op (headless notification is the default)")
	flag.Parse()
	if outCSV != "" {
		o.outputs = strings.Split(outCSV, ",")
	}

	if err := screencap.Available(); err != nil {
		fail(err.Error())
	}

	// Only one qr-recv at a time: a fresh press of the keybind ends the stale
	// run (and clears its notification / screen line) before starting.
	release := singleton.TakeOver("qr-recv")
	defer release()

	// Started without a terminal (niri keybind): progress goes to a transient
	// desktop notification, updated in place — no window, no terminal re-exec.
	// -wrap / QR_WRAP restores the old "re-exec in a small terminal" behaviour.
	if wrap || os.Getenv("QR_WRAP") != "" {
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

	// Resume across restarts: when a stream is latched, merge whatever we saved
	// from a previous run of the SAME payload. Then keep the state file fresh.
	stateDir, stateErr := collector.StateDir()
	if stateErr == nil {
		collector.PruneState(stateDir, 14*24*time.Hour)
		c.OnLock(func(id uint32) {
			if n := collector.LoadInto(c, stateDir, id); n > 0 {
				logf("resumed — %d chunks from a previous run", n)
			}
		})
		defer c.Save(stateDir) // persist progress on ANY exit (dismiss, kill, give-up)
	}
	lastSave := time.Now()

	ui := uiActive()
	if ui {
		logQuiet = true
		fmt.Print(uiEnter)
		defer fmt.Print(uiExit)
	}

	// No terminal → a compact transient notification, refreshed as chunks land.
	// -bar additionally draws a thin progress line at the top of the screen
	// (off by default: some compositors, e.g. niri via xwayland-satellite,
	// manage the override-redirect strip as a real window).
	var bar *xwin.Bar
	var prog *notify.Progress
	var lastNote time.Time
	if !ui {
		if barFlag {
			if b, err := xwin.OpenBar(4); err == nil {
				bar = b
				defer bar.Close()
			}
		}
		prog = notify.New()
	}
	var actedAt time.Time
	var actedMsg string
	note := func(force bool) {
		if bar != nil {
			bar.Set(c.Count(), c.Total)
		}
		if prog == nil || (!force && time.Since(lastNote) < 900*time.Millisecond) {
			return
		}
		lastNote = time.Now()
		acts := []notify.Action{{Key: "retry", Label: "Retry"}}
		// once the sender has looped and gaps remain, offer the resume actions
		// mid-flight — no need to wait for the transfer to give up.
		if c.HaveHeader() && c.CyclesSeen >= 1 && len(c.Missing()) > 0 {
			acts = append(acts,
				notify.Action{Key: "copy", Label: "Copy ranges"},
				notify.Action{Key: "show", Label: "Show"})
		}
		body := noteBody(c)
		if actedMsg != "" && time.Since(actedAt) < 6*time.Second {
			body = actedMsg + "\n" + body
		}
		prog.Show("qr-clip — receiving", body, acts...)
	}

	// Actions from the toast arrive on another goroutine; forward the ones that
	// need the collector to the main loop (which owns it) via actionCh.
	actionCh := make(chan string, 4)
	if prog != nil {
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case <-prog.Closed(): // swipe / × cancels the run
					cancel()
					return
				case key := <-prog.Actions():
					if key == "retry" {
						restartSelf() // singleton lock ends this run
						cancel()
						return
					}
					select {
					case actionCh <- key:
					default:
					}
				}
			}
		}()
	}
	handleActions := func() {
		for {
			select {
			case key := <-actionCh:
				switch key {
				case "copy":
					sys.Copy([]byte(c.MissingRanges()))
					actedMsg = "✓ ranges copied — still receiving"
				case "show":
					showText(resumeCmd(c))
					actedMsg = "✓ opened resume command — still receiving"
				}
				actedAt = time.Now()
				note(true) // the click closed the toast — bring it back, updated
			default:
				return
			}
		}
	}

	extractTo := ""
	// filled in once the header says it's an archive

	for {
		handleActions() // service Copy ranges / Show from the toast

		elapsed := time.Since(start)
		if !c.Locked() && elapsed >= o.noqr {
			return done(ctx, ui, bar, prog, actionCh, o.hold, c, start, extractTo,
				fmt.Errorf("no QR code detected on screen (%s)", o.noqr))
		}
		// A big multi-hundred-frame stream legitimately takes many minutes;
		// stretch the hard cap once we know how many chunks there are. Progress
		// (-give-up / -cycles) still bounds a stalled transfer.
		hardCap := o.timeout
		if c.Total > 200 {
			if grow := time.Duration(c.Total) * 4 * time.Second; grow > hardCap {
				hardCap = grow
			}
		}
		if elapsed >= hardCap {
			if c.Locked() {
				return done(ctx, ui, bar, prog, actionCh, o.hold, c, start, extractTo, incompleteErr("timeout after "+hardCap.String(), c))
			}
			return done(ctx, ui, bar, prog, actionCh, o.hold, c, start, extractTo,
				fmt.Errorf("no QR code detected on screen (%s)", hardCap))
		}

		var img image.Image
		select {
		case <-ctx.Done():
			if prog != nil {
				prog.Close() // dismissed / Ctrl-C — leave no toast
			}
			return fmt.Errorf("interrupted")
		case key := <-actionCh: // an action clicked — handle it now, don't wait for a grab
			actionCh <- key // put it back for handleActions at the loop top
			continue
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
		note(got > 0)

		if stateErr == nil && got > 0 && time.Since(lastSave) > 3*time.Second {
			c.Save(stateDir)
			lastSave = time.Now()
		}

		if c.Complete() {
			return done(ctx, ui, bar, prog, actionCh, o.hold, c, start, extractTo, extract(c, o.outDir))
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
				return done(ctx, ui, bar, prog, actionCh, o.hold, c, start, extractTo, incompleteErr(fmt.Sprintf(
					"sender looped %d× and %d/%d chunks still missing", c.CyclesSeen, c.Total-c.Count(), c.Total), c))
			}
			if c.CyclesSeen >= 1 && time.Since(lastProgress) >= o.give {
				return done(ctx, ui, bar, prog, actionCh, o.hold, c, start, extractTo,
					incompleteErr(fmt.Sprintf("stalled — no new chunk for %s after a full cycle", o.give), c))
			}
		}
	}
}

// done posts the final status (terminal line, progress line, notification) and
// returns err (nil = success). The notification is transient — it expires on
// its own; the caller closes the progress line via its deferred Close.
func done(ctx context.Context, ui bool, bar *xwin.Bar, prog *notify.Progress, actionCh <-chan string, hold time.Duration, c *collector.Collector, start time.Time, extractTo string, err error) error {
	if bar != nil {
		if err == nil {
			bar.Set(1, 0) // all green
		} else {
			bar.Set(c.Count(), c.Total)
		}
	}
	retry := notify.Action{Key: "retry", Label: "Retry"}
	linger := 4 * time.Second
	if prog != nil {
		switch {
		case err == nil && c.Mode == wire.ModeArchive:
			prog.Done("qr-clip ✓ received", extractSummary(c, extractTo), retry)
		case err == nil:
			prog.Done("qr-clip ✓ received", fmt.Sprintf("%d bytes on the clipboard", c.OrigLen), retry)
		case !c.Locked():
			prog.Close() // never saw a QR — no toast about it
		default:
			// incomplete: offer resume actions and keep the toast up longer so
			// the buttons are clickable.
			body := err.Error()
			if r := c.MissingRanges(); r != "" {
				body = fmt.Sprintf("missing %s  (chunk %d)", r, c.ChunkSize())
			}
			prog.Done("qr-clip ✗ incomplete", body, retry,
				notify.Action{Key: "copy", Label: "Copy ranges"},
				notify.Action{Key: "show", Label: "Show"})
			linger = 20 * time.Second
		}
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
	} else if prog != nil && c.Locked() {
		// Keep the final toast up. Its buttons still work: Copy ranges / Show
		// act and re-post the toast; Retry / dismiss cancel ctx and end the
		// wait. (retry/dismiss are handled by the action goroutine.)
		repost := func(did string) {
			re := []notify.Action{retry}
			title, body := "qr-clip ✓ received", "done"
			if c.MissingRanges() != "" {
				re = append(re,
					notify.Action{Key: "copy", Label: "Copy ranges"},
					notify.Action{Key: "show", Label: "Show"})
				title = "qr-clip ✗ incomplete"
				body = fmt.Sprintf("missing %s  (chunk %d)", c.MissingRanges(), c.ChunkSize())
			}
			if did != "" {
				body = "✓ " + did + "\n" + body
			}
			prog.Done(title, body, re...)
		}
		deadline := time.After(linger)
		for {
			select {
			case <-ctx.Done():
				return err
			case <-deadline:
				prog.Close()
				return err
			case key := <-actionCh:
				switch key {
				case "copy":
					sys.Copy([]byte(c.MissingRanges()))
					repost("ranges copied")
				case "show":
					showText(resumeCmd(c))
					repost("opened resume command")
				}
				deadline = time.After(linger) // reset — the user is interacting
			}
		}
	}
	return err
}

var extractedN int // files written by the last extract()

// extractSummary describes a finished archive extraction for the toast.
func extractSummary(c *collector.Collector, extractTo string) string {
	if extractedN == 1 {
		return "1 file → " + extractTo
	}
	return fmt.Sprintf("%d files → %s", extractedN, extractTo)
}

// noteBody is the one-line progress string shown in the notification.
func noteBody(c *collector.Collector) string {
	if !c.Locked() {
		return "scanning for a QR code…"
	}
	if !c.HaveHeader() {
		return fmt.Sprintf("%d chunks — waiting for the header", c.Count())
	}
	pct := 0
	if c.Total > 0 {
		pct = c.Count() * 100 / c.Total
	}
	return fmt.Sprintf("%d / %d chunks  (%d%%) · pass %d", c.Count(), c.Total, pct, c.CyclesSeen)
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
		extractedN = n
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
	msg := fmt.Sprintf("%s — got %d/%d, missing %s", reason, c.Count(), c.Total, c.MissingRanges())
	if rc := resumeCmd(c); rc != "" {
		msg += "\n  resume:  " + rc
	}
	return fmt.Errorf("%s", msg)
}

// resumeCmd is the qr-send command line that fills the gaps: same input, the
// original chunk size, and just the missing seqs.
func resumeCmd(c *collector.Collector) string {
	r, cs := c.MissingRanges(), c.ChunkSize()
	if r == "" || cs == 0 {
		return ""
	}
	return fmt.Sprintf("qr-send <same files> -chunk %d -only %s", cs, r)
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, "qr-recv:", msg)
	os.Exit(1)
}

var logQuiet bool // set while the status UI owns the screen
var wrap bool
var barFlag bool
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
