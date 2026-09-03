// Command qr-send streams text as an infinitely cycling sequence of QR codes.
//
//	qr-send -file PATH       read PATH
//	qr-send -                read stdin
//	qr-send "some text"      use args
//	echo hi | qr-send        read stdin
//	qr-send                  read the wl-paste clipboard
//	qr-send -float           (inside zellij) slurp input, relaunch in a
//	                         floating pane — for helix `:pipe-to qr-send -float`
//
// Keys: q/esc quit · space pause · +/- speed · r restart cycle
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"qr-clip/internal/input"
	"qr-clip/internal/payload"
	"qr-clip/internal/qrterm"
	"qr-clip/internal/wire"
)

const (
	minDelay     = 200 * time.Millisecond
	defaultDelay = 1200 * time.Millisecond
	stepDelay    = 200 * time.Millisecond
)

func main() {
	float := flag.Bool("float", false, "relaunch in a zellij floating pane (reads input first)")
	maxPer := flag.Int("per", 0, "cap QR codes per screen (0 = as many as the terminal fits)")
	fixedCols := flag.Int("cols", 0, "force QR codes per row (0 = auto)")
	file := flag.String("file", "", "read the payload from this file")
	flag.Parse()

	args := flag.Args()
	if *file != "" {
		args = []string{"--file", *file}
	}
	raw, src, err := input.Resolve(args)
	if err != nil {
		die(err)
	}
	if len(raw) == 0 {
		die(fmt.Errorf("input from %s is empty", src))
	}

	if *float {
		if err := relaunchFloating(raw); err != nil {
			die(err)
		}
		return
	}

	comp := payload.Compress(raw)
	id := wire.StreamID(comp)
	total := wire.NumChunks(len(comp))

	header := wire.EncodeHeader(wire.Header{
		StreamID: id, TotalChunks: total, OrigLen: len(raw), CompLen: len(comp),
	})
	data := make([]string, total)
	for seq := 0; seq < total; seq++ {
		data[seq] = wire.EncodeData(id, seq, comp)
	}

	modules, err := qrterm.Modules(header)
	if err != nil {
		die(err)
	}

	m := model{
		id: id, total: total, origLen: len(raw), compLen: len(comp), src: src,
		header: header, data: data, modules: modules,
		maxPer: *maxPer, fixedCols: *fixedCols,
		cols: 1, perData: 1, delay: defaultDelay,
	}
	if _, err := tea.NewProgram(m, tea.WithAltScreen()).Run(); err != nil {
		die(err)
	}
}

func die(err error) {
	fmt.Fprintln(os.Stderr, "qr-send:", err)
	os.Exit(1)
}

// relaunchFloating writes raw to a temp file and runs `qr-send -file` in a
// zellij floating pane, so helix can fire-and-forget via `:pipe-to`.
func relaunchFloating(raw []byte) error {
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
	f, err := os.CreateTemp("", "qr-clip-*.txt")
	if err != nil {
		return err
	}
	if _, err := f.Write(raw); err != nil {
		return err
	}
	f.Close()

	sh := fmt.Sprintf(`%q -file %q; rc=$?; rm -f %q; [ $rc -eq 0 ] || { echo; echo "qr-send exited $rc"; read -r _; }`,
		self, f.Name(), f.Name())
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
	header                  string
	data                    []string
	modules                 int // QR width in modules (same for every frame)
	maxPer, fixedCols       int // 0 = auto
	perData, cols           int // current layout: cells/screen (minus header), cols
	off, cycle              int // off = index of the first data chunk shown
	delay                   time.Duration
	paused                  bool
	gen                     int // invalidates stale ticks after a delay change / pause
	w, h                    int
}

// relayout recomputes cols/perData to fill a w×h terminal.
func (m *model) relayout() {
	const headerRows = 3 // title + sub + blank
	availRows := m.h - headerRows
	if availRows < 1 {
		availRows = 1
	}
	cols, rows := qrterm.GridFit(m.modules, m.w, availRows)
	if m.fixedCols > 0 {
		cols = m.fixedCols
	}
	per := cols*rows - 1 // one cell is the header
	if per < 1 {
		per = 1
	}
	if m.maxPer > 0 && per > m.maxPer-1 {
		per = m.maxPer - 1
		if per < 1 {
			per = 1
		}
	}
	if per > m.total {
		per = m.total
	}
	m.cols, m.perData = cols, per
	if m.off >= m.total {
		m.off = 0
	}
}

// screen returns the QR texts for the current page: header first, then a
// window of data chunks.
func (m model) screen() (texts []string, first, last int) {
	first = m.off
	last = m.off + m.perData
	if last > m.total {
		last = m.total
	}
	texts = append(texts, m.header)
	texts = append(texts, m.data[first:last]...)
	return texts, first, last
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
		case "q", "esc", "ctrl+c":
			return m, tea.Quit
		case " ":
			m.paused = !m.paused
			m.gen++
			if !m.paused {
				return m, m.tick()
			}
			return m, nil
		case "+", "=":
			if m.delay-stepDelay >= minDelay {
				m.delay -= stepDelay
			}
			m.gen++
			return m, m.tick()
		case "-", "_":
			m.delay += stepDelay
			m.gen++
			return m, m.tick()
		case "r", "R":
			m.off, m.cycle = 0, 0
			return m, nil
		}
		return m, nil

	case tickMsg:
		if msg.gen != m.gen || m.paused {
			return m, nil
		}
		m.off += m.perData
		if m.off >= m.total {
			m.off = 0
			m.cycle++
		}
		return m, m.tick()
	}
	return m, nil
}

var (
	titleStyle = lipgloss.NewStyle().Bold(true)
	dimStyle   = lipgloss.NewStyle().Faint(true)
)

func (m model) View() string {
	if m.w == 0 {
		return "qr-clip: starting…"
	}
	texts, first, last := m.screen()
	qr, err := qrterm.RenderGrid(texts, m.cols)
	if err != nil {
		return "render error: " + err.Error()
	}
	status := ""
	if m.paused {
		status = "  [PAUSED]"
	}
	head := titleStyle.Render(fmt.Sprintf("qr-clip  id=%08x  header + chunks %d–%d/%d  grid %dx%d  cycle=%d%s",
		m.id, first, last-1, m.total, m.cols, (m.perData+1+m.cols-1)/m.cols, m.cycle, status))
	sub := dimStyle.Render(fmt.Sprintf("%d chunks · %d B raw · %d B zstd · from %s   |   [q]uit [space]pause [+/-]speed [r]estart",
		m.total, m.origLen, m.compLen, m.src))
	return head + "\n" + sub + "\n\n" + qr
}
