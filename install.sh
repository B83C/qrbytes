#!/usr/bin/env bash
# qr-clip installer
#
#   ./install.sh            # install both binaries (default)
#   ./install.sh sender     # just qr-send   (the machine that shows QR codes)
#   ./install.sh receiver   # just qr-recv   (the machine that screenshots them)
#
# Build from source when Go is available, so local changes are installed.
# Otherwise use the prebuilt static binaries in dist/.
#
# Env: PREFIX (install prefix, default ~/.local) · QR_ARCH (override arch pick)
set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
PREFIX="${PREFIX:-$HOME/.local}"
BINDIR="$PREFIX/bin"

case "${QR_ARCH:-$(uname -m)}" in
  x86_64|amd64)  ARCH=amd64 ;;
  aarch64|arm64) ARCH=arm64 ;;
  *)             ARCH="${QR_ARCH:-$(uname -m)}" ;;
esac

install_one() {
  name="$1"
  out="$BINDIR/$name"
  prebuilt="$HERE/dist/$name.linux-$ARCH"
  mkdir -p "$BINDIR"

  if command -v go >/dev/null 2>&1 && [ -f "$HERE/go.mod" ]; then
    ( cd "$HERE" && CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o "$out" "./cmd/$name" )
    echo "[+] $out   (built from source)"
  elif [ -x "$prebuilt" ]; then
    install -m755 "$prebuilt" "$out"
    echo "[+] $out   (prebuilt $ARCH)"
  else
    echo "[x] no dist/$name.linux-$ARCH here and no go toolchain to build one." >&2
    echo "    on a machine with go:  make dist   then copy the dist/ folder over." >&2
    exit 1
  fi
}

check_receiver_deps() {
  missing=
  for c in grim wl-copy; do command -v "$c" >/dev/null 2>&1 || missing="$missing $c"; done
  if [ -n "$missing" ]; then
    echo "[!] receiver needs:$missing"
    echo "      Arch:   sudo pacman -S grim wl-clipboard"
    echo "      Debian: sudo apt install grim wl-clipboard"
    echo "      Fedora: sudo dnf install grim wl-clipboard"
  else
    echo "[+] receiver deps present (grim, wl-copy)"
  fi
  command -v dms >/dev/null 2>&1 || echo "[!] dms not found — notifications will be skipped (optional)"
}

# a launcher that files can be dropped onto (file managers, docks)
desktop_entry() {
  dir="${XDG_DATA_HOME:-$HOME/.local/share}/applications"
  mkdir -p "$dir"
  cat > "$dir/qr-send.desktop" <<EOF2
[Desktop Entry]
Type=Application
Name=qr-clip send
Comment=Show files as QR codes for qr-recv
Exec=$BINDIR/qr-send %F
Terminal=false
Categories=Utility;
EOF2
  echo "[+] $dir/qr-send.desktop   (drop files on it to send)"
}

check_sender_deps() {
  command -v zenity >/dev/null 2>&1 || echo "[!] install zenity for the graphical range input dialog"
}

case "${1:-both}" in
  sender)   install_one qr-send; desktop_entry; check_sender_deps ;;
  receiver) install_one qr-recv; check_receiver_deps ;;
  both)     install_one qr-send; desktop_entry; check_sender_deps; install_one qr-recv; check_receiver_deps ;;
  -h|--help) sed -n '2,13p' "$0"; exit 0 ;;
  *) echo "usage: $0 [sender|receiver|both]" >&2; exit 1 ;;
esac

cat <<'EOF'

Keybinds:

  helix  ~/.config/helix/config.toml   [keys.normal]
    "space-q" = ["select_all", ":pipe-to qr-send -float"]

  niri   ~/.config/niri/config.kdl     binds { }
    Mod+Period { spawn "qr-recv"; }

  niri   ~/.config/niri/config.kdl     (status window, floated top-right)
    window-rule {
        match app-id="qr-clip"
        open-floating true
        default-column-width { fixed 560 }
        default-window-height { fixed 220 }
        default-floating-position x=12 y=12 relative-to="top-right"
    }

  qr-recv with no terminal re-execs itself in one (foot/kitty/alacritty/…)
  with app-id "qr-clip" so the status view shows. Add -nowrap for headless.
EOF

case ":$PATH:" in
  *":$BINDIR:"*) ;;
  *) echo "" ; echo "[!] $BINDIR is not on PATH — add it to your shell profile" ;;
esac
