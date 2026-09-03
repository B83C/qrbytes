# qr-clip

Move text between machines with QR codes on screen — no network, just line of
sight. The sender splits zstd-compressed text into an **infinitely cycling**
grid of QR codes; the receiver screenshots the whole display in a loop, decodes
every code in each frame, reassembles over a cycle or two, and copies to the
clipboard.

Two static Go binaries, one per side. No `qrencode` / `zbarimg` / `zstd` /
`zellij` runtime dependency — the receiver only needs `grim` (+ `wl-copy`, and
`dms` for notifications).

## How it works

```
SENDER  (helix + zellij)                 RECEIVER  (niri)
────────────────────────                 ────────────────
Space+q  ->  :pipe-to qr-send -float      Win+.  ->  qr-recv
  slurp buffer                              grabber loop: grim -> stdout (PPM)
  zstd compress                             decoder loop, overlapped:
  split into 256 B chunks                     decode every QR in the frame (gozxing)
  render a grid of QR codes                   collect chunks by (streamID, seq)
  sized to the terminal                     when header + all N chunks present:
  loop forever, header always                 concat -> trim -> zstd -d -> wl-copy
  in the grid                               dms notify: done / error
```

Every frame is a **fixed-length** binary record (last chunk zero-padded),
base64'd so the QR is 8-bit clean. Equal length ⇒ every QR is the same
version/size, so the sender can tile them in a grid that never "zooms":

```
header : 'H' streamID(u32) totalChunks(u32) origLen(u32) compLen(u32)
data   : 'D' streamID(u32) seq(u32) totalChunks(u32) chunk[256]
```

Codes are drawn with Unicode **quarter blocks** (2×2 modules per character),
and the sender fits `cols × rows` of them to the live terminal size — resize the
window and the grid re-lays-out. One cell is always the header, so a receiver
that joins mid-stream syncs on the next frame.

`streamID = crc32(compressed)` — the receiver locks onto the first stream it
sees and ignores frames from any other, so restarting the sender with new text
never mixes payloads.

### Receiver stop conditions

| Outcome | Trigger | Notification |
|---------|---------|--------------|
| **done** | every chunk received | `done — N bytes copied` |
| **no-qr** | `-noqr` (8s) elapsed, no QR frame seen at all | `no QR code detected` |
| **timeout** | `-timeout` (90s) elapsed | lists missing chunks |
| **cycles** | sender looped `-cycles` (3) times, still missing | lists missing chunks |
| **stall** | `-stall` (60) grabs with no new chunk | lists missing chunks |

## Build & install

```bash
make            # -> dist/qr-send dist/qr-recv
make test
make install    # -> ~/.local/bin  (PREFIX=/usr/local make install to change)
```

### Offline / other arch

The sender machine needs nothing from the internet — it's one static binary.

```bash
make dist                      # builds dist/qr-{send,recv}.{amd64,arm64}
scp dist/qr-send.amd64  remote:~/.local/bin/qr-send
```

`go` 1.23+ to build. Runtime: `grim` + `wl-clipboard` on the receiver
(`dms` optional, for notifications). Nothing on the sender.

## Keybindings

### Helix — `~/.config/helix/config.toml`, `[keys.normal]`
```toml
# Space+q: whole buffer -> cycling QR stream in a zellij floating pane
"space-q" = ["select_all", ":pipe-to qr-send -float"]
```

### Zellij — `~/.config/zellij/config.kdl`, `keybinds { normal { } }`
```kdl
bind "Ctrl q" {
    Run "qr-send" {          // sends the clipboard
        floating true
        x "15%"; y "5%"; width "70%"; height "90%"
        close_on_exit true
    }
}
```

### Niri — `~/.config/niri/config.kdl`, `binds { }`
```kdl
Mod+Period { spawn "qr-recv"; }
```

## Sender keys

`q`/`esc` quit · `space` pause · `+`/`-` frame speed · `r` restart cycle

The grid auto-sizes to the terminal. Bigger window / smaller font = more codes
per frame = fewer cycles. `qr-send -per N` caps codes per screen, `-cols N`
forces the column count.

## Tuning

**Sender:** the grid fits the terminal automatically. Chunk size is fixed at
256 compressed bytes/frame (≈ a version-11 QR, dense but screenshot-safe).

**Receiver flags / env:** `-noqr`/`QR_NOQR`, `-timeout`/`QR_TIMEOUT`,
`-cycles`/`QR_MAX_CYCLES`, `-stall`/`QR_STALL`, `-interval`/`QR_INTERVAL`
(grabber pacing; decode overlaps it). Durations accept `8s`, `500ms`, or a bare
number (seconds).

## Self-test

`scripts/selftest.sh [bytes|file]` opens `qr-send` in a `foot` window, runs
`qr-recv` against the live screen, and diffs the clipboard. Needs a running
compositor.

## Layout

```
cmd/qr-send        sender TUI (bubbletea)
cmd/qr-recv        receiver capture loop
internal/wire      frame format + chunking
internal/payload   zstd
internal/qrterm    quarter-block render (skip2/go-qrcode) + decode (gozxing)
internal/wlshot    grim screenshot -> image.Image
internal/collector stream reassembly + cycle/missing tracking
internal/sys       dms notify / wl-copy
scripts/selftest.sh  live end-to-end test
legacy-shell/      the previous shell implementation
```

## Limits

zstd + 256 B/frame. A few KB of text = a handful of frames, one or two cycles.
Good for keys, URLs, snippets, configs. Not for large files.
