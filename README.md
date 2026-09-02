# qr-clip

Move text between machines with QR codes on screen — no network, just line of
sight. The sender splits zstd-compressed text into an **infinitely cycling**
sequence of QR frames; the receiver screenshots the whole display in a loop,
collects frames over a cycle or two, reassembles, and copies to the clipboard.

Two static Go binaries, one per side. No `qrencode` / `zbarimg` / `zstd` /
`zellij` runtime dependency — the receiver only needs `grim` (+ `wl-copy`, and
`dms` for notifications).

## How it works

```
SENDER  (helix + zellij)                 RECEIVER  (niri)
────────────────────────                 ────────────────
Space+q  ->  :pipe-to qr-send -float      Win+.  ->  qr-recv
  slurp buffer                              loop, every ~0.35s:
  zstd compress                               wlr screenshot via grim (-> stdout)
  split into N chunks                         decode every QR in the frame  (gozxing)
  qr-send TUI in a floating pane              collect chunks by (streamID, seq)
  loop forever:                             when all N present:
    header  H|id|N|origLen                    concat -> zstd -d -> wl-copy
    data    D|id|seq|N|<chunk>                dms notify: done / error
```

Each frame is a small binary record, base64'd so the QR is 8-bit clean:

```
header : 'H' streamID(u32) totalChunks(u32) origLen(u32)
data   : 'D' streamID(u32) seq(u32) totalChunks(u32) chunkBytes…
```

`streamID = crc32(compressed)` — the receiver locks onto the first stream it
sees and ignores frames from any other, so restarting the sender with new text
never mixes payloads. A header frame leads every cycle so a receiver that joins
late still learns the geometry.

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

## Tuning

**Sender:** none needed; chunk size is fixed at 700 compressed bytes/frame
(≈ a version-20 QR, comfortably scannable from a screenshot).

**Receiver flags / env:** `-noqr`/`QR_NOQR`, `-timeout`/`QR_TIMEOUT`,
`-cycles`/`QR_MAX_CYCLES`, `-stall`/`QR_STALL`, `-interval`/`QR_INTERVAL`.
Durations accept `8s`, `500ms`, or a bare number (seconds).

## Layout

```
cmd/qr-send        sender TUI (bubbletea)
cmd/qr-recv        receiver capture loop
internal/wire      frame format + chunking
internal/payload   zstd
internal/qrterm    QR render (skip2/go-qrcode) + decode (makiuchi-d/gozxing)
internal/wlshot    grim screenshot -> image.Image
internal/collectorstream reassembly + cycle/missing tracking
internal/sys       dms notify / wl-copy
legacy-shell/      the previous shell implementation
```

## Limits

zstd + ~700 B/frame. A few KB of text = a handful of frames, one or two cycles.
Good for keys, URLs, snippets, configs. Not for large files.
