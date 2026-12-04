# qr-clip

Move text **and files** between machines with QR codes on screen — no network,
just line of sight. `qr-send` shows a zstd-compressed payload as QR codes in a
graphical window; `qr-recv` screenshots the display, decodes, and either copies
text to the clipboard or writes the files out. Small payloads (most snippets,
URLs, keys) fit **one QR** — one screenshot and you're done. Larger ones tile a
grid, cycling only what doesn't fit at once.

```
qr-send "some text"          # -> receiver's clipboard
qr-send a.txt b.png ./dir    # -> receiver writes them under -out
qr-send -file key.pem        # one file
qr-send -dir ./project       # one directory
```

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
SENDER                                  RECEIVER  (niri)
──────                                  ────────────────
zstd compress                           Win+.  ->  qr-recv
 payload ≤ ~2.9 KB compressed ?                        grab each powered-on monitor
   -> one QR ('W' frame)                  decode every QR in the frame  (gozxing)
   else -> header + data chunks           whole frame  -> done in one grab
 draw in an X11 window, as many           else collect chunks by (streamID, seq)
 codes as fit at the best scale;          when all present:
 cycle only the overflow                    concat -> trim -> zstd -d -> clipboard
```

Frames are raw bytes (QR byte mode is 8-bit clean; no base64):

```
whole  : 'W' streamID origLen mode compressed…    (fits one QR, ≤ ~2.9 KB compressed)
header : 'H' streamID totalChunks origLen compLen cycle mode
data   : 'D' streamID seq totalChunks chunk[chunkSize]                   (fixed length)
```

- **whole frame** — when the compressed payload fits a single version-40 QR
  (~2.9 KB compressed = often 10+ KB of text), the whole transfer is one static code: the
  receiver needs exactly one screenshot.
- **streamID** = `crc32(compressed)` — the receiver locks onto the first stream
  and ignores any other, so restarting the sender never mixes payloads.
- **cycle** — the sender's loop counter, in every header, so the receiver knows
  how many passes have gone by without guessing from frame order.
- data QRs are fixed-length (last chunk zero-padded) so every code is the same
  size and the grid never "zooms".
- The graphical window is a **managed fullscreen window**
  (`_NET_WM_STATE_FULLSCREEN`) with a one-line status caption at the top. A
  single whole-payload code is drawn ~⅔ of the screen (a screen-filling QR
  with fat modules is *harder* for the screenshot decoder to lock onto); a
  grid **scales to fill the monitor** (the one under the mouse pointer on a
  multi-head desktop), cycles forever, and **re-shuffles the code layout each
  frame** so a decoder that missed a few last grab groups them differently
  next time. Live keys `[`/`]` change the chunk size and `<`/`>` the QR
  scale. Close it with `Q` / `esc`, the close button, or `Ctrl-C`; `-tui`
  forces the terminal renderer.

### Progress

Run without a terminal, `qr-recv` reports through **one transient desktop
notification** (`org.freedesktop.Notifications`), updated in place —
`3 / 8 chunks (37%) · pass 2` → `✓ received — 8 files → …` — then cleared a few
seconds after finishing. It's always the same toast (replaced, never stacked).
**Dismissing it (swipe / ×) cancels the transfer.** A run that never sees a QR
closes the toast silently.

If the daemon supports notification **actions** (mako, dunst, GNOME, …) the
toast carries buttons:

- **Retry** — restart `qr-recv` with the same args (fresh scan).
- on an incomplete transfer, **Copy ranges** (the missing seqs onto the
  clipboard) and **Show** (opens a small terminal with the full
  `qr-send … -chunk N -only …` line as selectable text).

Only one `qr-recv` runs at a time: pressing the keybind again **ends the
previous run** (and its toast / screen line) before starting.

`-bar` adds a **thin line across the top of the monitor** (X/Xwayland) — full
width is the whole transfer, received chunks turn **green**, missing stays
**red**, all-green for a beat on success. Off by default: some compositors
(niri via xwayland-satellite) manage the strip as a real window instead of an
overlay.

Run `qr-recv` **in a terminal**, or pass **`-wrap`** (re-execs in a small
`foot`/`kitty`/… window), for the full view — a progress bar plus a **per-chunk
minimap** (`█` have · `·` missing · `▒` partial):

```
qr-clip 7deb6742  cyc 2  0:18   → /home/you/dl
███████████░░░░░░░░░░░░░░  47/83
██████·███·████████████████·███████·██·····
████████████████████·███████·············
```

`-hold` (3s) keeps that window up after finishing; a negative value waits for a
keypress. Off Linux there's no notification backend, so use a terminal / `-wrap`.

### Stop conditions

| Outcome  | Trigger                                              |
|----------|-----------------------------------------------------|
| **done** | header + every chunk received → clipboard / extract  |
| no-qr    | `-noqr` (12s) elapsed with nothing decoded            |
| timeout  | `-timeout` (240s) elapsed                            |
| cycles   | sender's loop counter hit `-cycles` (8), still short |
| give-up  | no new chunk for `-give-up` (25s, only after a full sender cycle)                    |

An incomplete finish prints a `resume:` line with the missing seq ranges and
the chunk size — see [Resuming a partial transfer](#resuming-a-partial-transfer).

## Platform notes

|             | Linux (Wayland)              | Windows            |
|-------------|------------------------------|-------------------|
| screenshot  | `grim` per output            | Win32 BitBlt per display |
| clipboard   | `wl-copy` / `wl-paste`       | native            |
| `-float`    | zellij floating pane         | n/a (error)       |
| sender window | X11 / Xwayland             | native Win32       |
| drag & drop | onto the `qr-send` launcher (`install.sh` adds one) | onto `qr-send.exe` or its window |
| hotkey      | your compositor's config     | `qr-recv.exe` setup window |

### Windows

- **Send:** drag files or folders onto `qr-send.exe` (or a shortcut to it).
  Double-clicking it opens a window you can drop onto, or press **V** to send
  the clipboard. Dropping more files on the sending window switches to them.
- **Receive:** double-click `qr-recv.exe` once. Press a key combination in the
  box (default Ctrl+Alt+Q), keep *Start with Windows* ticked, and Save. A
  small background listener then starts a scan in its own console window on
  each press. *Remove hotkey* undoes it. `qr-recv -setup` opens the same
  window from a terminal.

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
```

Progress shows up as a corner notification — no window, no config. Pass
`-wrap` (or set `QR_WRAP`) if you'd rather it re-exec in a small terminal
(foot / kitty / alacritty / wezterm / ghostty, app-id `qr-clip`); then this
window-rule floats it top-right:

```kdl
window-rule {
    match app-id="qr-clip"
    open-floating true
    default-column-width { fixed 560 }
    default-window-height { fixed 220 }
    default-floating-position x=12 y=12 relative-to="top-right"
}
```

**zellij** (optional — sends the clipboard) — `keybinds { normal { } }`
```kdl
bind "Ctrl q" { Run "qr-send" { floating true; x "15%"; y "5%"; width "70%"; height "90%"; close_on_exit true } }
```

## Sender

Positional args that **exist on disk** (files and/or directories) are packed
and sent as an archive the receiver writes out; otherwise the args are literal
text for the clipboard. `-file` / `-dir` are shortcuts for a single item.

```bash
qr-send report.pdf notes.md ./assets     # 3 items -> one archive
qr-send "$(cat secret)"                   # literal text -> clipboard
```

Keys (GUI + TUI): **`Q`** or `esc` quit · `space` pause · `+`/`-` speed ·
`[`/`]` chunk size · `<`/`>` QR scale · **`p`** paste a resend list from the
clipboard · **`o`** edit it · `r` restart cycle. Lowercase `q` does nothing
(so a stray keypress can't kill a long transfer).

**`p`** reads the clipboard, pulls the seq ranges (a whole
`qr-send … -only 3-9,42` line works — it takes the part after `-only`), and
applies them as `-only` immediately. In the graphical window **`o`** opens an
inline editor for manual tweaks: `v` / `Ctrl-V` pastes, Backspace/Del erase a
char, `Ctrl-W` a token, `Ctrl-U` the line; `Enter` applies, `Esc` cancels,
empty sends everything again.

| flag | default | |
|------|---------|--|
| `PATH...` | | files/dirs to send (must exist; else treated as text) |
| `-file PATH` | | send one file |
| `-dir PATH` | | send a whole directory (tar; the receiver extracts it) |
| `-tui` | | force the terminal half-block view (default is a graphical window) |
| `-margin N` | 3 | graphical window: percent left clear on each side; raise it if edges get cut off |
| `-scale N` | auto | window px per QR module — auto picks the largest at which the whole grid fits |
| `-chunk N` | auto | compressed bytes per QR when splitting — auto grows with payload size (up to ~2.9 KB) so a big folder is hundreds of frames, not thousands |
| `-only 3-9,42` | | resend just those data seqs — pair with `-chunk N` from `qr-recv`'s resume line |
| `-delay D` | 800ms | time each screen is shown (only when cycling) |
| `-mono` | | black-and-white codes (default: colour, 3 codes per cell) |
| `-min-delay` / `-step` | 150ms | bounds for the `+`/`-` keys |
| `-per N` / `-cols N` | auto | cap codes per screen / force column count |
| `-float` | | relaunch in a zellij floating pane, terminal view (helix uses this) |

### Resuming a partial transfer

If a transfer is incomplete after a full cycle, `qr-recv` prints e.g.:

```
✗ got 179/184, missing 42,55-58,120
  resume:  qr-send <same files> -chunk 256 -only 42,55-58,120
```

Rerun `qr-send` with the **same input** plus those two flags (the seq→byte
mapping depends on the chunk size, so it must match). `qr-send` then cycles
only those codes, so the receiver — which keeps what it already has — fills
the gaps without replaying the whole stream.

If `qr-send` is already running, don't restart it: press **`p`** to read the
clipboard and apply it as `-only` in one step, or **`o`** to open a
standard text entry dialog (requires `zenity`). So the round-trip is: **Copy ranges** on the receiver's toast → **`p`**
on the sender.

`qr-recv` also **remembers progress across restarts** — the received chunks
are saved under the system temporary directory, e.g.
`/tmp/qr-clip-<uid>/<streamID>.qrc` on Linux (`$TMPDIR` if set). Temporary
files may be removed by the system, including on reboot. If it's killed,
dismissed, or you press the keybind again, a run
against the *same* payload picks up where it left off. State files older than
two weeks are pruned; a mismatched chunk size just starts fresh.

The graphical window is the default; it needs X or Xwayland — including a
plain `ssh -X` / X11-forwarded `$DISPLAY`. If the X connection can't be
opened or drops mid-run, `qr-send` prints why and falls back to the terminal
renderer, which works over a bare SSH session with no `-X`. `-tui` (and the
`-float` path) force the terminal. On a multi-monitor desktop the window
covers whichever output holds the mouse pointer (via RandR).

### Sending files and folders

```bash
qr-send a.txt b.png ./myproject    # any mix — one tar + zstd stream
qr-send -dir ./myproject           # single-dir shortcut
```

Every item is stored under its base name, so on the receiver they land
directly in `-out` — files as files, `./myproject/` as a folder. `-out` is
created if missing (default the current dir) and **existing files are
overwritten** (read-only ones too). Duplicate base names get a `-2`, `-3` …
suffix. Symlinks are skipped.

QR bandwidth is ~2 KB per frame, so a big folder is still slow — roughly a
minute per 100 KB compressed, over one or two cycles. `qr-send` prints a
warning past ~400 frames, and `qr-recv` stretches its hard timeout for large
streams. Skip `node_modules`/`.git` and keep the camera steady.

## Receiver

Flags (each also an env var): `-noqr`/`QR_NOQR`, `-timeout`/`QR_TIMEOUT`,
`-give-up`/`QR_GIVEUP`, `-cycles`/`QR_MAX_CYCLES`, `-hold`/`QR_HOLD` (how long
the terminal view lingers after finishing), `-interval`/`QR_INTERVAL` (grab
pacing; decode overlaps it), `-output`/`QR_OUTPUT` (comma-separated monitor
names, default all), `-out DIR` (where files/dirs extract, default `.`),
`-wrap`/`QR_WRAP` (re-exec in a small terminal instead of a notification),
`-bar` (extra thin progress line on screen).
Durations take `8s`, `500ms`, or a bare number of seconds.

## Colour and pacing

The graphical sender stacks three QR codes in the red, green and blue
channels of each cell by default: 3x the data per screen. `qr-recv` detects it
by itself. If a heavily compressed link blurs the colours (check with the link
probe), use `qr-send -mono`.

The sender sizes the codes and grid to fill its window and regrids if the
window changes. It cannot see what the receiver gets, so the time per screen
(`-delay`, 800 ms) is the one setting to tune: when a transfer finishes,
`qr-recv` reports the average speed and, if the pace was off, says whether to
speed the sender up (`+`) or slow it down (`-`).

## Lost frames

The first pass sends every chunk once. After that `qr-send` shows endless
*repair* frames (fountain coding): each is the XOR of a random half of a block
of up to 256 chunks. The receiver finishes once it holds about as many frames
as there are chunks, plus a couple per block, whichever ones were lost. So
there is nothing to resend or wait for; if the receiver reports gaps, just
leave the sender running. `-only` still resends exact chunks if you ask.

## Link probe

To see what a remote-desktop link (VNC, RDP) preserves, run
`qr-send -probe probe.gif` on the remote, open the GIF in a browser at 100%
zoom, then run `qr-recv -probe` locally in a terminal. It reports how often
plain and RGB-layered codes were readable at 2, 3 and 4 px per module.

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
internal/qrterm      render (skip2/go-qrcode) + decode via gozxing multi- AND single-QR readers
internal/screencap   screenshot -> image.Image, per output  (grim / Win32, build-tagged)
internal/collector   reassembly, missing/cycle tracking
internal/input       resolve stdin / args / clipboard
internal/archive     tar pack/unpack for files + dirs (path-traversal guarded)
internal/sys         clipboard read/write, per OS
internal/notify      transient progress notification + dismiss-to-cancel (D-Bus, Linux)
internal/singleton   one-qr-recv-at-a-time pidfile lock (Linux)
internal/collector   … + resume-across-restarts state file (~/.local/state/qr-clip)
internal/xwin        fullscreen QR window: X11 (Linux) / Win32 (Windows), + thin progress bar
internal/winapi      raw Win32 calls: windows, drag & drop, hotkey, console, DPI
scripts/selftest.sh  live end-to-end test (Linux)
dist/*               committed prebuilt binaries (rebuild: make dist)
```

## Limits

Throughput is bounded by the screen, the remote-desktop link and the
capture rate: tens of KB/s is typical (a simulated Windows-to-Windows run
moved 325 KB in 5 s). Fine for configs, source trees and documents; slow for
anything in the hundreds of MB.
