#!/usr/bin/env bash
set -euo pipefail

# Offline qr-clip installer — just run this on the remote machine
DEST="${QR_CLIP_DIR:-$HOME/.local}"
BINDIR="$DEST/bin"

echo "[+] Installing qr-clip to $BINDIR ..."
mkdir -p "$BINDIR"
cp bin/* "$BINDIR/"
chmod +x "$BINDIR"/{qrencode,zstd,qr-send,qr-recv,qr-stdin,qr-float}

# sender needs nothing from the internet: bundled static qrencode + zstd,
# everything else is coreutils/util-linux (base64 cut sha1sum stty wc printf).
# bundled binaries are x86_64 — on aarch64 run ../build-zbarimg.sh style rebuild
# or drop in your own static qrencode/zstd.
case "$(uname -m)" in
  x86_64|amd64) : ;;
  *) echo "[!] bundled qrencode/zstd are x86_64; replace $BINDIR/{qrencode,zstd} for $(uname -m)" ;;
esac
"$BINDIR/qrencode" --version >/dev/null 2>&1 && "$BINDIR/zstd" --version >/dev/null 2>&1 \
  && echo "[+] bundled qrencode + zstd run OK" \
  || echo "[!] bundled qrencode/zstd failed to run on this machine"

echo ""
echo "=== SENDER: add to ~/.config/helix/config.toml under [keys.normal]: ==="
echo ""
cat << 'EOF'
# Space-q: send the whole buffer as a cycling QR stream in a zellij floating pane
"space-q" = ["select_all", ":pipe-to qr-float"]
EOF

echo ""
echo "=== SENDER: add to ~/.config/zellij/config.kdl (keybinds { normal { }): ==="
echo ""
cat << 'EOF'
        // Ctrl+q: cycling QR stream of the clipboard in a floating pane
        bind "Ctrl q" {
            Run "sh" "-c" "qr-send" {
                floating true
                x "15%"
                y "5%"
                width "70%"
                height "90%"
                close_on_exit true
            }
        }
EOF

echo ""
echo "=== RECEIVER (niri): add to ~/.config/niri/config.kdl inside binds { }: ==="
echo ""
cat << 'EOF'
    // Win+.  capture screen, decode the QR stream, copy to clipboard
    Mod+Period { spawn "qr-recv"; }
EOF

echo ""
echo "[+] Done."
echo "    - ~/.local/bin must be in PATH"
echo "    - SENDER needs zellij running for the floating pane"
echo "    - RECEIVER needs: grim, zbarimg (zbar-tools), wl-clipboard, dms (notifications)"
echo "    - In helix: Space then q  ->  QR stream cycles forever; scan with Win+."
