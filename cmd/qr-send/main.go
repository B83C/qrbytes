// Command qr-send shows a payload as an infinitely cycling grid of QR codes.
// qr-recv on another machine screenshots and reassembles it.
//
//	qr-send a.txt b.png ./dir   send those files/dirs — receiver writes them out
//	qr-send -file PATH           send one file
//	qr-send -dir PATH            send one directory
//	qr-send -                    read stdin -> clipboard text
//	qr-send "some text"          use the args -> clipboard text
//	echo hi | qr-send            read stdin -> clipboard text
//	qr-send                      read the clipboard (Windows double-click: a
//	                             window you drop files and folders onto)
//	qr-send -float               (inside zellij) read input, relaunch floating
//	                             — for helix `:pipe-to qr-send -float`
//
// A positional arg is treated as a path only if it exists on disk; otherwise
// every arg is joined as literal text.
//
// Resume a partial transfer: qr-recv prints a "resume:" line with the missing
// seq ranges and the chunk size — rerun with the SAME input plus
// `-chunk N -only 3-9,42`.
//
// Keys: Q/esc quit · space pause · +/- speed · [ ] chunk · < > scale · r restart
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"qr-clip/internal/archive"
	"qr-clip/internal/input"
	"qr-clip/internal/payload"
	"qr-clip/internal/qrterm"
	"qr-clip/internal/sys"
	"qr-clip/internal/wire"
	"qr-clip/internal/xwin"
)

type config struct {
	float, tui, mono      bool
	maxPer, fixedCols     int
	file, dir             string
	delay, minDelay, step time.Duration
	chunk, scale, margin  int
	only, probe           string
	relaunchMode          int
	relaunchRaw           string
}

func main() {
	var c config
	flag.BoolVar(&c.float, "float", false, "relaunch in a zellij floating pane (reads input first)")
	flag.IntVar(&c.maxPer, "per", 0, "cap QR codes per screen (0 = as many as fit)")
	flag.IntVar(&c.fixedCols, "cols", 0, "force QR codes per row (0 = auto)")
	flag.StringVar(&c.file, "file", "", "send this one file (receiver writes it to disk)")
	flag.StringVar(&c.dir, "dir", "", "send this directory (tarred; receiver extracts it)")
	flag.DurationVar(&c.delay, "delay", 800*time.Millisecond, "time each screen of QR codes is shown (qr-recv suggests a value for your link)")
	flag.DurationVar(&c.minDelay, "min-delay", 150*time.Millisecond, "floor for the +/- speed keys")
	flag.DurationVar(&c.step, "step", 100*time.Millisecond, "+/- key increment")
	flag.IntVar(&c.chunk, "chunk", wire.DefaultChunkSize, "compressed bytes per QR when the payload needs splitting")
	flag.StringVar(&c.only, "only", "", "resend just these data seqs (e.g. 3-9,42) from qr-recv's 'resume' line — needs the same input and -chunk")
	flag.BoolVar(&c.tui, "tui", false, "force the terminal view instead of a graphical window")
	flag.IntVar(&c.scale, "scale", 0, "gui: pixels per QR module (0 = auto)")
	flag.IntVar(&c.relaunchMode, "_mode", 0, "")   // internal: payload mode for -float relaunch
	flag.StringVar(&c.relaunchRaw, "_raw", "", "") // internal: verbatim payload file for -float relaunch
	flag.StringVar(&c.probe, "probe", "", "write the link-test GIF to this file and exit (read it with qr-recv -probe)")
	flag.IntVar(&c.margin, "margin", 3, "gui: percent of the window left clear on each side (raise it if edges get cut off)")
	flag.BoolVar(&c.mono, "mono", false, "gui: black-and-white codes only (default: 3 codes stacked in red/green/blue)")
	colour := flag.Bool("color", true, "gui: stack 3 QR codes in red/green/blue (-color=false is -mono)")
	flag.Parse()
	c.mono = c.mono || !*colour
	c.margin = min(max(c.margin, 0), 25)

	if c.probe != "" {
		f, err := os.Create(c.probe)
		if err != nil {
			die(err)
		}
		if err := qrterm.WriteProbe(f); err != nil {
			die(err)
		}
		if err := f.Close(); err != nil {
			die(err)
		}
		fmt.Printf("wrote %s — open it on the remote at 100%% zoom, then run qr-recv -probe\n", c.probe)
		return
	}

	// Collect paths to send as files: -dir, -file, and any positional args that
	// exist on disk. If none, fall through to text (stdin / args / clipboard).
	var paths []string
	if c.dir != "" {
		paths = append(paths, c.dir)
	}
	if c.file != "" {
		paths = append(paths, c.file)
	}
	textArgs := flag.Args()
	if c.file == "" && c.dir == "" && len(textArgs) > 0 && allExist(textArgs) {
		paths, textArgs = textArgs, nil
	}

	gui := !c.tui && !c.float
	var win *xwin.Window
	if gui && launchedByDoubleClick() && len(paths) == 0 && len(textArgs) == 0 && c.relaunchRaw == "" {
		// started from Explorer with nothing to send: ask for a drop
		w, err := xwin.Open("qr-clip — drop files to send")
		if err != nil {
			die(err)
		}
		win = w
		releaseConsole()
		dropped, clip := waitForDrop(win)
		if dropped == nil && !clip {
			win.Close()
			return
		}
		paths = dropped
	}

	for {
		m, err := buildModel(c, paths, textArgs)
		if err != nil {
			if win != nil {
				win.Close()
			}
			die(err)
		}
		if m.raw != nil { // -float: handed off to a zellij pane
			return
		}
		if !gui {
			break
		}
		if win == nil {
			w, err := xwin.Open("qr-clip — sending")
			if err != nil {
				fmt.Fprintln(os.Stderr, "qr-send: no graphical window ("+err.Error()+"), using the terminal")
				runTUI(m)
				return
			}
			win = w
			releaseConsole() // the window is the UI now
		}
		next, err := runGUI(m, win)
		if err != nil {
			// the X connection died: carry on in the terminal
			fmt.Fprintln(os.Stderr, "qr-send: graphical window lost ("+err.Error()+"), using the terminal")
			m.layers = 0
			runTUI(m)
			return
		}
		if next == nil {
			win.Close()
			return
		}
		paths, textArgs = next, nil // files dropped on the window: send those
	}
	m, err := buildModel(c, paths, textArgs)
	if err != nil {
		die(err)
	}
	if m.raw == nil {
		runTUI(m)
	}
}

func runTUI(m model) {
	m.layers = 0 // a terminal can't show the colour layers
	if _, err := tea.NewProgram(m, tea.WithAltScreen()).Run(); err != nil {
		die(err)
	}
}

// buildModel reads the input and frames it. For -float it relaunches in zellij
// instead and returns a model with raw set.
func buildModel(c config, paths, textArgs []string) (model, error) {
	var raw []byte
	var src string
	mode := c.relaunchMode

	switch {
	case c.relaunchRaw != "":
		b, err := os.ReadFile(c.relaunchRaw)
		if err != nil {
			return model{}, err
		}
		raw, src = b, "payload"
	case len(paths) > 0:
		tarball, err := archive.PackPaths(paths)
		if err != nil {
			return model{}, err
		}
		raw, mode = tarball, wire.ModeArchive
		src = pathsLabel(paths)
	default:
		var err error
		raw, src, err = input.Resolve(textArgs)
		if err != nil {
			return model{}, err
		}
	}
	if len(raw) == 0 {
		return model{}, fmt.Errorf("input from %s is empty", src)
	}

	if c.float {
		// forward the display flags to the relaunched process
		fwd := []string{
			"-delay", c.delay.String(),
			"-min-delay", c.minDelay.String(),
			"-step", c.step.String(),
			"-chunk", strconv.Itoa(c.chunk),
			"-per", strconv.Itoa(c.maxPer),
			"-cols", strconv.Itoa(c.fixedCols),
		}
		if c.only != "" {
			fwd = append(fwd, "-only", c.only)
		}
		if err := relaunchFloating(raw, mode, fwd); err != nil {
			return model{}, err
		}
		return model{raw: raw}, nil
	}

	comp := payload.Compress(raw)
	delay := max(c.delay, c.minDelay)

	// Scale the chunk size with the payload unless the user pinned -chunk: a
	// 128-byte frame turns a 1 MB folder into ~8000 tiny codes the receiver
	// can't keep up with. The GUI re-tunes this further to fit the screen.
	cs := c.chunk
	if cs == wire.DefaultChunkSize {
		cs = autoChunk(len(comp))
	}

	// -only: resend just the missing seqs. The seq→byte mapping depends on the
	// chunk size, so it must match the original run — take -chunk verbatim.
	var sel []int
	if c.only != "" {
		if c.chunk == wire.DefaultChunkSize {
			return model{}, fmt.Errorf("-only needs -chunk N matching the original run (see qr-recv's resume line)")
		}
		cs = c.chunk
		var err error
		sel, err = wire.ParseRanges(c.only)
		if err != nil {
			return model{}, fmt.Errorf("-only: %w", err)
		}
	}

	m := model{
		id: wire.StreamID(comp), origLen: len(raw), compLen: len(comp), src: src,
		comp: comp, mode: mode, sel: sel,
		maxPer: c.maxPer, fixedCols: c.fixedCols, cols: 1, perData: 1,
		delay: delay, minDelay: c.minDelay, step: c.step, scale: c.scale,
		margin: c.margin,
	}
	if !c.mono {
		m.layers = qrterm.Layers
	}
	if err := m.rebuild(cs); err != nil {
		return model{}, err
	}
	if m.total > 400 {
		fmt.Fprintf(os.Stderr, "qr-send: %s → %d QR frames (~%s compressed). "+
			"This is slow over QR — expect several minutes.\n", src, m.total, humanBytes(len(comp)))
	}
	if sel != nil {
		switch {
		case m.whole != "":
			fmt.Fprintln(os.Stderr, "qr-send: -only ignored — this payload is a single QR")
			m.sel = nil
		case m.sel == nil:
			return model{}, fmt.Errorf("-only: none of those seqs exist for this payload at -chunk %d "+
				"(wrong file, or wrong -chunk)", cs)
		default:
			fmt.Fprintf(os.Stderr, "qr-send: resending %d seq(s) of stream %08x at chunk %d\n",
				len(m.sel), m.id, cs)
		}
	}
	return m, nil
}

func die(err error) {
	fmt.Fprintln(os.Stderr, "qr-send:", err)
	os.Exit(1)
}

// autoChunk picks compressed-bytes-per-frame from the compressed size so the
// frame count stays manageable: small payloads keep small frames (fit a small
// terminal), large ones use near-max frames (~2.9 KB) to cut the count.
func autoChunk(compLen int) int {
	switch {
	case compLen <= wire.WholeMax:
		return wire.DefaultChunkSize // fits one 'W' frame anyway
	case compLen <= 8<<10:
		return 256
	case compLen <= 64<<10:
		return 1024
	default:
		return wire.WholeMax // ~2940 B — the most a single QR holds
	}
}

func humanBytes(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// allExist reports whether every arg names something on disk (so the args are
// paths to send, not literal text).
func allExist(args []string) bool {
	for _, a := range args {
		if _, err := os.Stat(a); err != nil {
			return false
		}
	}
	return true
}

// pathsLabel is a short "src" description for a set of packed paths.
func pathsLabel(paths []string) string {
	bases := make([]string, len(paths))
	for i, p := range paths {
		bases[i] = filepath.Base(p)
	}
	if len(bases) == 1 {
		return bases[0]
	}
	return fmt.Sprintf("%d items (%s)", len(bases), strings.Join(bases, ", "))
}

// relaunchFloating writes raw to a temp file and runs `qr-send -file` in a
// zellij floating pane, so helix can fire-and-forget via `:pipe-to`.
func relaunchFloating(raw []byte, mode int, fwd []string) error {
	if os.Getenv("ZELLIJ") == "" {
		return fmt.Errorf("-float needs to run inside zellij")
	}
	zj, err := exec.LookPath("zellij")
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		self = "qr-send"
	}
	f, err := os.CreateTemp("", "qr-clip-*.bin")
	if err != nil {
		return err
	}
	if _, err := f.Write(raw); err != nil {
		return err
	}
	f.Close()

	quoted := make([]string, len(fwd))
	for i, a := range fwd {
		quoted[i] = fmt.Sprintf("%q", a)
	}
	sh := fmt.Sprintf(`%q -_raw %q -_mode %d %s; rc=$?; rm -f %q; [ $rc -eq 0 ] || { echo; echo "qr-send exited $rc"; read -r _; }`,
		self, f.Name(), mode, strings.Join(quoted, " "), f.Name())
	cmd := exec.Command(zj, "run", "--floating",
		"--width", "70%", "--height", "90%", "--x", "15%", "--y", "5%",
		"--name", "qr-send", "--close-on-exit", "--", "sh", "-c", sh)
	return cmd.Run()
}

type tickMsg struct{ gen int }

type model struct {
	id                      uint32
	total, origLen, compLen int
	src                     string
	comp                    []byte // compressed payload
	mode                    int
	st                      wire.Stream
	data                    []string
	sel                     []int  // real data-seqs to cycle (nil = all 0..total-1)
	whole                   string // non-empty: entire payload in one QR, no cycling
	modules                 int    // QR width in modules (same for every frame)
	maxPer, fixedCols       int    // 0 = auto
	scale                   int    // gui px/module, 0 = auto
	margin                  int    // gui: clear border, percent of the window per side
	raw                     []byte // set when -float handed the payload off
	layers                  int    // gui codes stacked per cell (0/1 = black and white)
	perData, cols           int    // current layout: data cells/screen, cols
	withHeaderCell          bool
	fit                     int // 0 = grid fits, 1 = only a lone QR fits, 2 = nothing fits
	off, cycle              int // off = index of the first data chunk shown
	delay, minDelay, step   time.Duration
	paused                  bool
	gen                     int // invalidates stale ticks after a delay change / pause
	w, h                    int
}

// rebuild (re)frames the payload at the given chunk size: a single 'W' frame
// if it fits one QR, otherwise a header + N data frames. Sets whole/st/data/
// total/modules.
func (m *model) rebuild(chunkSize int) error {
	m.whole, m.data, m.st = "", nil, wire.Stream{}
	if whole, ok := wire.EncodeWhole(m.comp, m.origLen, m.mode); ok {
		m.whole, m.total = whole, 1
		n, err := qrterm.Modules(whole)
		m.modules = n
		return err
	}
	st := wire.NewStream(m.comp, chunkSize, m.mode)
	m.st = st
	m.total = st.NumChunks()
	m.data = make([]string, m.total)
	for seq := 0; seq < m.total; seq++ {
		m.data[seq] = st.Data(seq)
	}
	// keep only in-range selected seqs (a -only list from a stale run may name
	// seqs that no longer exist at this chunk size)
	if m.sel != nil {
		keep := m.sel[:0]
		for _, s := range m.sel {
			if s >= 0 && s < m.total {
				keep = append(keep, s)
			}
		}
		m.sel = keep
		if len(m.sel) == 0 {
			m.sel = nil
		}
	}
	n, err := qrterm.Modules(st.Header(m.origLen, 0))
	m.modules = n
	return err
}

// seqAt maps a data-page index (0-based, over the selection) to the real seq.
func (m model) seqAt(i int) int {
	if m.sel == nil {
		return i
	}
	return m.sel[i]
}

// dataCount is how many data frames are in the cycle (selection or all).
func (m model) dataCount() int {
	if m.sel == nil {
		return m.total
	}
	return len(m.sel)
}

// perCell is how many frames one grid cell carries.
func (m model) perCell() int { return max(1, m.layers) }

func clampPer(per, maxPer, total int) int {
	if per < 1 {
		per = 1
	}
	if maxPer > 0 && per > maxPer-1 {
		per = maxPer - 1
	}
	if per < 1 {
		per = 1
	}
	if per > total {
		per = total
	}
	return per
}

// relayout recomputes the layout so View never overflows the w×h terminal.
// Margins are deliberately generous: terminals under-report usable rows often
// enough (tab bars, fractional scaling, late SIGWINCH) that a tight fit clips.
func (m *model) relayout() {
	if m.whole != "" {
		m.withHeaderCell = false
		m.cols, m.perData = 1, 0
		qw, qh := m.modules, (m.modules+1)/2
		if qw <= m.w-1 && qh <= m.h-2 {
			m.fit = 1
		} else {
			m.fit = 2
		}
		return
	}
	qw, qh := m.modules, (m.modules+1)/2 // half-block QR size in chars

	// Grid mode: title + blank + grid, with a safety margin.
	availCols := m.w - 3
	availRows := m.h - 4
	cols, rows := qrterm.GridFit(m.modules, availCols, availRows)
	if m.fixedCols > 0 {
		cols = m.fixedCols
	}
	for cols > 1 {
		if w, _ := qrterm.Span(m.modules, cols, rows); w <= availCols {
			break
		}
		cols--
	}
	for rows > 1 {
		if _, h := qrterm.Span(m.modules, cols, rows); h <= availRows {
			break
		}
		rows--
	}
	gw, gh := qrterm.Span(m.modules, cols, rows)
	cells := cols * rows

	switch {
	case cells >= 2 && gw <= availCols && gh <= availRows:
		m.fit = 0
		m.withHeaderCell = true
		m.cols = cols
		m.perData = clampPer(cells-1, m.maxPer, m.dataCount()) // one cell is the header
	case qw <= m.w-1 && qh <= m.h-2:
		// no room for the title/grid — show a single lone QR, no chrome
		m.fit = 1
		m.withHeaderCell = false
		m.cols, m.perData = 1, 1
	default:
		m.fit = 2 // QR bigger than the whole terminal
	}
	if m.off >= m.dataCount() {
		m.off = 0
	}
}

// repairing reports whether the first pass is over, so screens now carry
// fountain repair frames. A -only selection resends exactly what was asked.
func (m model) repairing() bool { return m.sel == nil && m.cycle > 0 }

// frame is the data-page slot i's QR text: the chunk on the first pass, a new
// repair frame on every later one.
func (m model) frame(i int) string {
	if m.repairing() {
		return m.st.Repair(uint32((m.cycle-1)*m.dataCount() + i))
	}
	return m.data[m.seqAt(i)]
}

// screen returns the QR texts for the current page and the data-page indices it
// covers (first..last-1 over the selection; first == -1 means "header only").
func (m model) screen() (texts []string, first, last int) {
	if m.whole != "" {
		return []string{m.whole}, 0, m.total
	}
	n := m.dataCount()
	header := m.st.Header(m.origLen, m.cycle)
	if m.withHeaderCell {
		first = m.off
		last = min(m.off+m.perData, n)
		texts = append(texts, header)
		for i := first; i < last; i++ {
			texts = append(texts, m.frame(i))
		}
		return texts, first, last
	}
	// lone-QR mode: page 0 is the header, page k>0 is selection item k-1
	if m.off == 0 {
		return []string{header}, -1, -1
	}
	i := m.off - 1
	return []string{m.frame(i)}, i, i + 1
}

// advance moves to the next page, wrapping and counting cycles.
func (m *model) advance() {
	if m.whole != "" {
		return // one static frame
	}
	n := m.dataCount()
	if m.withHeaderCell {
		m.off += m.perData
		if m.off >= n {
			m.off = 0
			m.cycle++
		}
		return
	}
	m.off++
	if m.off > n { // 0..n inclusive (0 = header)
		m.off = 0
		m.cycle++
	}
}

func (m model) Init() tea.Cmd { return m.tick() }

func (m model) tick() tea.Cmd {
	g := m.gen
	return tea.Tick(m.delay, func(time.Time) tea.Msg { return tickMsg{gen: g} })
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.relayout()
		return m, nil

	case tea.KeyMsg:
		switch msg.String() {
		case "Q", "esc", "ctrl+c":
			return m, tea.Quit
		case " ":
			m.paused = !m.paused
			m.gen++
			if !m.paused {
				return m, m.tick()
			}
			return m, nil
		case "+", "=":
			if m.delay-m.step >= m.minDelay {
				m.delay -= m.step
			}
			m.gen++
			return m, m.tick()
		case "-", "_":
			m.delay += m.step
			m.gen++
			return m, m.tick()
		case "r", "R":
			m.off, m.cycle = 0, 0
			return m, nil
		case "p", "P", "ctrl+v": // paste a seq-range list, resend just those
			if m.whole == "" {
				if b, err := sys.Paste(); err == nil {
					if sel, e := wire.ParseRanges(sanitizeRanges(string(b))); e == nil {
						m.sel = sel
						m.rebuild(m.st.ChunkSize())
						m.off, m.cycle = 0, 0
						m.relayout()
					}
				}
			}
			return m, nil
		case "o", "O": // clear the resend list — send everything again
			m.sel = nil
			m.rebuild(m.st.ChunkSize())
			m.off, m.cycle = 0, 0
			m.relayout()
			return m, nil
		}
		return m, nil

	case tickMsg:
		if msg.gen != m.gen || m.paused {
			return m, nil
		}
		m.advance()
		return m, m.tick()
	}
	return m, nil
}

var (
	titleStyle = lipgloss.NewStyle().Bold(true)
	warnStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("11"))
)

func (m model) View() string {
	if m.w == 0 {
		return "qr-clip: starting…"
	}

	if m.fit == 2 {
		return warnStyle.Render("qr-clip: window too small") + "\n" +
			fmt.Sprintf("one QR needs %d×%d chars, have %d×%d.\nshrink the font, enlarge the window, or lower -chunk.",
				m.modules, (m.modules+1)/2, m.w, m.h)
	}

	texts, first, last := m.screen()
	qr, err := qrterm.RenderGrid(texts, m.cols)
	if err != nil {
		return "render error: " + err.Error()
	}

	if m.fit == 1 {
		return truncate(qr, m.h) // lone QR, no chrome
	}

	label := fmt.Sprintf("seq %d–%d", m.seqAt(first), m.seqAt(max(first, last-1)))
	if first < 0 {
		label = "header"
	} else if m.repairing() {
		label = "repair"
	}
	status := ""
	if m.paused {
		status = " [PAUSED]"
	}
	if m.sel != nil {
		status += fmt.Sprintf(" resend×%d", len(m.sel))
	}
	head := titleStyle.Render(fmt.Sprintf("qr-clip %08x  %s/%d  chunk %d  %s  c%d%s",
		m.id, label, m.total, m.st.ChunkSize(), m.delay, m.cycle, status))
	return truncate(head+"\n\n"+qr, m.h)
}

// truncate keeps at most n lines so bubbletea's alt-screen never bottom-aligns.
func truncate(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, "\n")
}
