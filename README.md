# qr-clip

Move text between machines with QR codes on screen — no network, just line of
sight. `qr-send` shows zstd-compressed text as an **infinitely cycling grid** of
QR codes; `qr-recv` screenshots the display in a loop, decodes every code,
reassembles over a cycle or two, and copies the result to the clipboard.

Two static Go binaries, **Linux and Windows** (amd64 + arm64). On Linux the
receiver needs `grim` + `wl-clipboard`;
Windows needs nothing. The sender needs nothing on either OS.

## Quick start

**Linux**
```bash
./install.sh            # -> ~/.local/bin, prints the keybinds
```

**Windows** (PowerShell)
```powershell
.\install.ps1           # -> %LOCALAPPDATA%\Programs\qr-clip, added to PATH
```

Prebuilt binaries for all four targets ship in `dist/`, so a plain checkout
installs with no toolchain and no internet. If a prebuilt for your platform is
missing and `go` is present, `install.sh` builds from source.

**No git / no go on the target** — `make archive` produces `qr-clip.tar.gz`
(all binaries + both installers). On the target:

```bash
tar xzf qr-clip.tar.gz && cd qr-clip && ./install.sh   # or  .\install.ps1
```

## How it works

```
SENDER  (helix + zellij)                RECEIVER  (niri)
───────────────────────                 ────────────────
Space+q -> :pipe-to qr-send -float       Win+.  ->  qr-recv
  read buffer, zstd compress               grab each monitor:  grim -o … -t ppm -
  split into chunks (128 B)                 decode every QR in the frame  (gozxing)
  draw a QR grid sized to the terminal      collect chunks by (streamID, seq)
  loop forever; the header (with the        once header + all N chunks are in:
  loop counter) sits in every grid            concat -> trim -> zstd -d -> wl-copy
```

Frames are fixed-length binary records, base64'd for an 8-bit-clean QR. Equal
length ⇒ every QR is the same size, so the grid never "zooms" as frames change.

```
header : 'H' streamID(u32) totalChunks(u32) origLen(u32) compLen(u32) cycle(u32) mode(u32)
data   : 'D' streamID(u32) seq(u32) totalChunks(u32) chunk[chunkSize]
```

- **streamID** = `crc32(compressed)` — the receiver locks onto the first stream
  it sees and ignores any other, so restarting the sender never mixes payloads.
- **cycle** — the sender's loop counter, in every header. The receiver reads it
  instead of guessing passes from frame order (meaningless once a screenshot
  holds a whole grid).
- QR codes are **half blocks** (`▀`, one module per column, two per row) so the
  modules stay square — decoders reject a stretched grid.
- The grid **auto-fits the terminal** on resize. Too small for even one QR →
  it says so with the exact size needed.

### Status window & notification

A desktop notification (`org.freedesktop.Notifications`) fires when the transfer
finishes or fails. While running, if `qr-recv` has a terminal it draws a compact
live view — a progress bar plus a **per-chunk minimap** (`█` have · `·` missing
· `▒` partial):

```
qr-clip 7deb6742  cyc 2  0:18   → /home/you/dl
███████████░░░░░░░░░░░░░░  47/83
██████·███·████████████████·███████·██·····
████████████████████·███████·············
```

`-hold` (3s) keeps the window up after finishing; a negative value waits for a
keypress. With no
terminal (`spawn "qr-recv"` directly) it runs headless and logs to stderr.

### Stop conditions

| Outcome  | Trigger                                              |
|----------|-----------------------------------------------------|
| **done** | header + every chunk received → clipboard / extract  |
| no-qr    | `-noqr` (8s) elapsed with nothing decoded            |
| timeout  | `-timeout` (120s) elapsed                            |
| cycles   | sender's loop counter hit `-cycles` (4), still short |
| give-up  | no new chunk for `-give-up` (20s)                    |

## Platform notes

|             | Linux (Wayland)              | Windows            |
|-------------|------------------------------|-------------------|
| screenshot  | `grim` per output            | Win32 BitBlt per display |
| clipboard   | `wl-copy` / `wl-paste`       | native            |
| `-float`    | zellij floating pane         | n/a (error)       |

The sender's grid auto-fits the terminal on any OS. On Windows run `qr-send`
in Windows Terminal; it needs no external tools.

## Building

```bash
make            # dist/qr-send  dist/qr-recv  (host)
make test
make install    # -> ~/.local/bin   (PREFIX=/usr/local make install)
make dist       # dist/qr-{send,recv}.{linux,windows}-{amd64,arm64}[.exe]
make archive    # qr-clip.tar.gz — all binaries + both installers
```

Go 1.21+. `CGO_ENABLED=0` — every target is a single static file.

## Keybinds (Linux)

**helix** — `~/.config/helix/config.toml`, `[keys.normal]`
```toml
"space-q" = ["select_all", ":pipe-to qr-send -float"]
```

**niri** — `~/.config/niri/config.kdl`

```kdl
binds {
    Mod+Period { spawn "qr-recv"; }
}

// float the status window in the top-right corner
window-rule {
    match app-id="qr-clip"
    open-floating true
    default-column-width { fixed 560 }
    default-window-height { fixed 220 }
    default-floating-position x=12 y=12 relative-to="top-right"
}
```

Started without a terminal, `qr-recv` re-execs itself inside one (foot / kitty /
alacritty / wezterm / ghostty) with app-id `qr-clip`, so the status view is
visible and the window-rule can place it. `-nowrap` / `QR_NOWRAP` runs it
headless instead.

**zellij** (optional — sends the clipboard) — `keybinds { normal { } }`
```kdl
bind "Ctrl q" { Run "qr-send" { floating true; x "15%"; y "5%"; width "70%"; height "90%"; close_on_exit true } }
```

## Sender

Keys: `q`/`esc` quit · `space` pause · `+`/`-` speed · `r` restart cycle

| flag | default | |
|------|---------|--|
| `-file PATH` | | read the payload from a file |
| `-dir PATH` | | send a whole directory (tar; the receiver extracts it) |
| `-chunk N` | 128 | **density knob** — bytes per QR. Raise (e.g. `-chunk 256`) for denser codes and fewer frames; needs a bigger window. Lower for a smaller QR. |
| `-gui` | | show the grid in a **graphical window** (X / Xwayland) — much denser than a terminal |
| `-scale N` | 3 | `-gui`: pixels per QR module (lower = denser, 2 is usually still readable) |
| `-delay D` | 1.2s | time each screen is shown |
| `-min-delay` / `-step` | 150ms | bounds for the `+`/`-` keys |
| `-per N` / `-cols N` | auto | cap codes per screen / force column count |
| `-float` | | relaunch in a zellij floating pane (helix uses this; forwards the other flags) |

`-gui` fits many more codes per screen than a terminal (no character-cell
limit) — pair it with `-chunk 256` for the fewest cycles. Falls back to the
terminal view if it can't open a window.

Bigger window / smaller font ⇒ more codes per screen ⇒ fewer cycles.

### Sending a folder

```bash
qr-send -dir ./myproject           # tars + zstd-compresses, streams as QR
```

The receiver detects it and extracts under `-out` (default the current dir), so
`./myproject/` reappears there. A folder is a lot of frames — expect minutes
per MB. `zstd` handles source trees well; skip `node_modules`/`.git` yourself.

## Receiver

Flags (each also an env var): `-noqr`/`QR_NOQR`, `-timeout`/`QR_TIMEOUT`,
`-give-up`/`QR_GIVEUP`, `-cycles`/`QR_MAX_CYCLES`, `-hold`/`QR_HOLD` (how long
the status window lingers after finishing), `-interval`/`QR_INTERVAL` (grab
pacing; decode overlaps it), `-output`/`QR_OUTPUT` (comma-separated monitor
names, default all), `-out DIR` (where a `-dir` stream extracts, default `.`).
Durations take `8s`, `500ms`, or a bare number of seconds.

## Self-test

```bash
scripts/selftest.sh [bytes | file]
```

Opens `qr-send` in a `foot` window, runs `qr-recv` against the live screen,
diffs the clipboard. Needs a running Wayland compositor.

## Layout

```
cmd/qr-send          grid TUI (bubbletea)
cmd/qr-recv          per-monitor capture + decode loop
internal/wire        frame format, chunking, stream id, loop counter
internal/payload     zstd
internal/qrterm      half-block render (skip2/go-qrcode) + decode (makiuchi-d/gozxing)
internal/screencap   screenshot -> image.Image, per output  (grim / Win32, build-tagged)
internal/collector   reassembly, missing/cycle tracking
internal/input       resolve stdin / file / args / clipboard
internal/sys         clipboard write, per OS
internal/notify      desktop notification (D-Bus, Linux)
internal/xwin        minimal X11 window for qr-send -gui (Linux)
scripts/selftest.sh  live end-to-end test (Linux)
dist/*               committed prebuilt binaries (rebuild: make dist)
```

## Limits

zstd + 128 B/frame. A few KB of text is a handful of frames and one or two
cycles. Good for keys, URLs, snippets, configs — not large files.
