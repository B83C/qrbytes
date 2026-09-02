# qr-clip

Transfer text between machines with QR codes on screen. No network — just line
of sight. Large text is split into chunks and shown as an **infinitely cycling**
QR stream; the receiver captures the full screen, collects chunks over 1–2
cycles, reassembles, and copies to the clipboard.

## How it works

```
SENDER (helix + zellij)                RECEIVER (niri)
──────────────────────                 ───────────────
Space+q in helix                       Win+.  -> qr-recv
  -> select whole buffer                 -> grim full-screen grab (loop)
  -> :pipe-to qr-float                    -> zbarimg decodes every QR in frame
  -> zstd compress + base64              -> collect chunks by (id, seq)
  -> split into N chunks                 -> when all N present:
  -> qr-send TUI in floating pane           base64 -d | zstd -d -> wl-copy
  -> loop forever:                        -> dms notification: done / error
       header frame  (QH|id|N|...)
       chunk 0..N-1  (QD|id|seq|N|data)
```

The sender never stops. The receiver stops on one of:

| Outcome   | Trigger                                             | Notification            |
|-----------|-----------------------------------------------------|-------------------------|
| success   | all chunks received                                 | `done — N bytes copied` |
| no-qr     | no QR frame seen in `QR_NOQR` seconds (default 8)   | `no QR code detected`   |
| timeout   | `QR_TIMEOUT` seconds elapsed (default 90)           | lists missing chunks    |
| cycles    | sender looped `QR_MAX_CYCLES` times (default 3)     | lists missing chunks    |
| stall     | `QR_STALL` captures with no new chunk (default 60)  | lists missing chunks    |

A stream `id` (sha1 prefix of the payload) tags every frame, so the receiver
locks onto the first stream it sees and ignores frames from a different send.

## Wire format

One QR per frame, no newlines inside a frame:

```
header : QH|<id>|<total>|<origlen>|<b64len>
chunk  : QD|<id>|<seq>|<total>|<b64data>
```

## Install

```bash
# network installer — downloads static qrencode + zstd
./install.sh sender      # remote machine (shows QR)
./install.sh receiver    # niri machine (decodes QR)
./install.sh both

# or fully offline (binaries bundled in offline/bin)
cd offline && ./install.sh
```

`~/.local/bin` must be on `PATH`.

## Dependencies

**Sender:** `qrencode`, `zstd` (bundled static x86_64 binaries — no internet
needed), plus coreutils/util-linux (`base64 cut sha1sum stty wc`); helix, zellij.
`awk`, `clear`, `wl-paste` are used if present but not required.

**Receiver:** `grim`, `zbar-tools` (`zbarimg`), `wl-clipboard` (`wl-copy`),
`dms` (DankMaterialShell, for notifications), `zstd`.

```bash
# Arch
sudo pacman -S zbar-tools grim wl-clipboard zstd
```

## Keybindings

### Helix — `~/.config/helix/config.toml` under `[keys.normal]`
```toml
# Space+q: whole buffer -> cycling QR stream in a zellij floating pane
"space-q" = ["select_all", ":pipe-to qr-float"]
```

### Zellij — `~/.config/zellij/config.kdl` inside `keybinds { normal { } }`
```kdl
bind "Ctrl q" {
    Run "sh" "-c" "qr-send" {   // sends the clipboard instead of the buffer
        floating true
        x "15%"; y "5%"; width "70%"; height "90%"
        close_on_exit true
    }
}
```

### Niri — `~/.config/niri/config.kdl` inside `binds { }`
```kdl
Mod+Period { spawn "qr-recv"; }
```

## Commands

| Command            | Description                                                        |
|--------------------|-------------------------------------------------------------------|
| `qr-send [-\|--file P\|"text"]` | Stream input as a cycling QR TUI (clipboard if no arg) |
| `qr-float`         | helix `:pipe-to` target — runs `qr-send` in a zellij floating pane |
| `qr-stdin`         | helix `:pipe-to` target — runs `qr-send` in the current terminal   |
| `qr-recv`          | Capture screen, decode the stream, copy to clipboard, notify       |
| `qr-send-img [f]`  | One-shot: clipboard -> single PNG (small text only)                |

`qr-send` keys: `q` quit · `space` pause · `+`/`-` speed · `r` restart cycle.

## Tuning (env vars)

**Sender:** `QR_CHUNK` (base64 chars/frame, default 800), `QR_DELAY` (s/frame,
default 1.2), `QR_ECLEVEL` (`L`/`M`/`Q`/`H`, default `M`).

**Receiver:** `QR_NOQR` (bail if no QR on screen at all, default 8s),
`QR_TIMEOUT` (90), `QR_MAX_CYCLES` (3), `QR_STALL` (60),
`QR_INTERVAL` (capture period seconds, default 0.35),
`QR_GRAB_TIMEOUT` (kill a hung grim/zbarimg, default 5s).

Lower `QR_CHUNK` if the QR is too dense to scan from the receiver's screen grab;
raise `QR_DELAY` if the receiver misses frames.

## Size

zstd + base64, ~800 chars/frame. A few KB of text = a handful of frames and one
or two cycles. Good for URLs, keys, snippets, configs — not large files.

## Building zbarimg from source

```bash
./build-zbarimg.sh          # x86_64
./build-zbarimg.sh aarch64  # arm64
```

Requires Docker. Produces a static musl `zbarimg` in `offline/bin/`.
