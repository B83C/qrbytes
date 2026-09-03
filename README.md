# qr-clip

Move text between machines with QR codes on screen — no network, just line of
sight. `qr-send` shows zstd-compressed text as an **infinitely cycling grid** of
QR codes; `qr-recv` screenshots the display in a loop, decodes every code,
reassembles over a cycle or two, and copies the result to the clipboard.

Two static Go binaries, one per side. The receiver needs `grim` and `wl-copy`
(`dms` optional, for notifications); the sender needs nothing but itself.

## Quick start

```bash
./install.sh            # installs qr-send and qr-recv to ~/.local/bin
```

Then add the keybinds it prints (helix `space-q`, niri `Mod+Period`).

Static amd64/arm64 binaries ship in `dist/`, so a plain `git clone` installs
with no toolchain and no internet. If a prebuilt for your arch is missing and
`go` is present, it builds from source.

**Offline sender machine** — no git, no go: `make archive` here produces
`qr-clip.tar.gz` (~7 MB, binaries + installer only). On the target:

```bash
tar xzf qr-clip.tar.gz && cd qr-clip && ./install.sh sender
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
header : 'H' streamID(u32) totalChunks(u32) origLen(u32) compLen(u32) cycle(u32)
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

### Receiver stop conditions

| Outcome  | Trigger                                              |
|----------|-----------------------------------------------------|
| **done** | header + every chunk received → `wl-copy` + notify   |
| no-qr    | `-noqr` (8s) elapsed with nothing decoded            |
| timeout  | `-timeout` (120s) elapsed                            |
| cycles   | sender's loop counter hit `-cycles` (4), still short |
| give-up  | no new chunk for `-give-up` (20s)                    |

The failure notification lists the missing chunk indices (first 12).

## Building

```bash
make            # dist/qr-send  dist/qr-recv
make test
make install    # -> ~/.local/bin   (PREFIX=/usr/local make install)
make dist       # static amd64 + arm64 -> dist/qr-{send,recv}.<arch>
```

Go 1.21+.

## Keybinds

**helix** — `~/.config/helix/config.toml`, `[keys.normal]`
```toml
"space-q" = ["select_all", ":pipe-to qr-send -float"]
```

**niri** — `~/.config/niri/config.kdl`, `binds { }`
```kdl
Mod+Period { spawn "qr-recv"; }
```

**zellij** (optional — sends the clipboard) — `keybinds { normal { } }`
```kdl
bind "Ctrl q" { Run "qr-send" { floating true; x "15%"; y "5%"; width "70%"; height "90%"; close_on_exit true } }
```

## Sender

Keys: `q`/`esc` quit · `space` pause · `+`/`-` speed · `r` restart cycle

| flag | default | |
|------|---------|--|
| `-file PATH` | | read the payload from a file |
| `-chunk N` | 128 | compressed bytes per QR — smaller = smaller QR, more frames |
| `-delay D` | 1.2s | time each screen is shown |
| `-min-delay` / `-step` | 150ms | bounds for the `+`/`-` keys |
| `-per N` / `-cols N` | auto | cap codes per screen / force column count |
| `-float` | | relaunch in a zellij floating pane (helix uses this) |

Bigger window / smaller font ⇒ more codes per screen ⇒ fewer cycles.

## Receiver

Flags (each also an env var): `-noqr`/`QR_NOQR`, `-timeout`/`QR_TIMEOUT`,
`-give-up`/`QR_GIVEUP`, `-cycles`/`QR_MAX_CYCLES`, `-interval`/`QR_INTERVAL`
(grab pacing; decode overlaps it), `-output`/`QR_OUTPUT` (comma-separated
monitor names, default all), `-quiet`/`QR_QUIET` (no notifications — they can
overlay a QR when both ends share one screen). Durations take `8s`, `500ms`, or
a bare number of seconds.

## Self-test

```bash
scripts/selftest.sh [bytes | file]
```

Opens `qr-send` in a `foot` window, runs `qr-recv -quiet` against the live
screen, diffs the clipboard. Needs a running Wayland compositor.

## Layout

```
cmd/qr-send          grid TUI (bubbletea)
cmd/qr-recv          per-monitor capture + decode loop
internal/wire        frame format, chunking, stream id, loop counter
internal/payload     zstd
internal/qrterm      half-block render (skip2/go-qrcode) + decode (makiuchi-d/gozxing)
internal/wlshot      grim screenshot -> image.Image (per output)
internal/collector   reassembly, missing/cycle tracking
internal/input       resolve stdin / file / args / clipboard
internal/sys         dms notify, wl-copy
scripts/selftest.sh  live end-to-end test
dist/*.{amd64,arm64} committed prebuilt binaries (rebuild: make dist)
```

## Limits

zstd + 128 B/frame. A few KB of text is a handful of frames and one or two
cycles. Good for keys, URLs, snippets, configs — not large files.
