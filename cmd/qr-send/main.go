// Command qr-send streams text as an infinitely cycling sequence of QR codes.
//
//	qr-send --file PATH      read PATH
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
	flag.Parse()

	raw, src, err := input.Resolve(flag.Args())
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

	// frame texts for one cycle: header, then each data chunk
	frames := make([]string, 0, total+1)
	labels := make([]string, 0, total+1)
	frames = append(frames, wire.EncodeHeader(wire.Header{StreamID: id, TotalChunks: total, OrigLen: len(raw)}))
	labels = append(labels, "header")
	for seq := 0; seq < total; seq++ {
		frames = append(frames, wire.EncodeData(id, seq, comp))
		labels = append(labels, fmt.Sprintf("frame %d/%d", seq+1, total))
	}

	m := model{
		id: id, total: total, origLen: len(raw), compLen: len(comp), src: src,
		frames: frames, labels: labels, delay: defaultDelay,
	}
	if _, err := tea.NewProgram(m, tea.WithAltScreen()).Run(); err != nil {
		die(err)
	}
}

func die(err error) {
	fmt.Fprintln(os.Stderr, "qr-send:", err)
	os.Exit(1)
}

// relaunchFloating writes raw to a temp file and runs `qr-send --file` in a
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

	sh := fmt.Sprintf(`%q --file %q; rc=$?; rm -f %q; [ $rc -eq 0 ] || { echo; echo "qr-send exited $rc"; read -r _; }`,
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
	frames, labels          []string
	idx, cycle              int
	delay                   time.Duration
	paused                  bool
	gen                     int // invalidates stale ticks after a delay change / pause
	w, h                    int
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
			m.idx, m.cycle = 0, 0
			return m, nil
		}
		return m, nil

	case tickMsg:
		if msg.gen != m.gen || m.paused {
			return m, nil
		}
		m.idx++
		if m.idx >= len(m.frames) {
			m.idx = 0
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
	qr, err := qrterm.Render(m.frames[m.idx])
	if err != nil {
		return "render error: " + err.Error()
	}
	status := ""
	if m.paused {
		status = "  [PAUSED]"
	}
	head := titleStyle.Render(fmt.Sprintf("qr-clip  id=%08x  %s  cycle=%d%s",
		m.id, m.labels[m.idx], m.cycle, status))
	sub := dimStyle.Render(fmt.Sprintf("%d chunks · %d B raw · %d B zstd · from %s   |   [q]uit [space]pause [+/-]speed [r]estart",
		m.total, m.origLen, m.compLen, m.src))
	return head + "\n" + sub + "\n\n" + qr
}
