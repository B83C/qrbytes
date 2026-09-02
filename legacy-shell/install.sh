#!/usr/bin/env bash
set -euo pipefail

# qr-clip installer
# Usage:
#   ./install.sh sender    # remote machine — shows QR codes
#   ./install.sh receiver  # local niri machine — decodes QR codes
#   ./install.sh both      # everything

DEST="${QR_CLIP_DIR:-$HOME/.local}"
BINDIR="$DEST/bin"
SCRIPTDIR="$(cd "$(dirname "$0")" && pwd)"

# map uname -m to GitHub release arch names
case "$(uname -m)" in
  x86_64)  ARCH="amd64" ;;
  aarch64) ARCH="arm64" ;;
  *)       ARCH="$(uname -m)" ;;
esac

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m'

info()  { echo -e "${GREEN}[+]${NC} $*"; }
warn()  { echo -e "${YELLOW}[!]${NC} $*"; }
err()   { echo -e "${RED}[x]${NC} $*" >&2; }

download() {
  local url="$1" dest="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fSL --progress-bar "$url" -o "$dest"
  elif command -v wget >/dev/null 2>&1; then
    wget -q --show-progress "$url" -O "$dest"
  else
    err "need curl or wget"; exit 1
  fi
}

install_sender_bins() {
  info "Installing sender binaries (static musl)..."
  mkdir -p "$BINDIR"

  local qr_url="https://github.com/whoisnian/static-binaries/releases/download/v20260301.0/qrencode_v20260301.0_linux_${ARCH}"
  info "  downloading qrencode..."
  download "$qr_url" "$BINDIR/qrencode"
  chmod +x "$BINDIR/qrencode"

  local zstd_url="https://github.com/isac322/static-bin/releases/download/zstd-full%401.5.7/${ARCH}"
  info "  downloading zstd..."
  download "$zstd_url" "$BINDIR/zstd"
  chmod +x "$BINDIR/zstd"

  info "sender binaries installed to $BINDIR"
}

check_receiver_deps() {
  info "Checking receiver dependencies..."
  local missing=()
  for cmd in zbarimg grim wl-copy; do
    if ! command -v "$cmd" >/dev/null 2>&1; then
      missing+=("$cmd")
    fi
  done
  if [ ${#missing[@]} -gt 0 ]; then
    warn "Missing: ${missing[*]}"
    echo "  Install with your package manager:"
    echo "    Arch:     sudo pacman -S zbar-tools grim wl-clipboard"
    echo "    Debian:   sudo apt install zbar-tools grim wl-clipboard"
    echo "    Fedora:   sudo dnf install zbar-tools grim wl-clipboard"
    echo ""
  else
    info "All receiver dependencies satisfied"
  fi
  command -v dms >/dev/null 2>&1 || warn "dms (DankMaterialShell) not found — notifications disabled"
}

install_scripts() {
  info "Installing scripts to $BINDIR..."
  mkdir -p "$BINDIR"
  for script in qr-send qr-send-img qr-recv qr-float qr-stdin; do
    cp "$SCRIPTDIR/bin/$script" "$BINDIR/$script"
    chmod +x "$BINDIR/$script"
  done
  info "scripts installed"
}

show_niri_config() {
  echo ""
  info "Add this to ~/.config/niri/config.kdl (inside the binds block):"
  echo ""
  echo '    // QR code clipboard receiver (Win+.)'
  echo '    Mod+Period { spawn "qr-recv"; }'
  echo ""
}

show_zellij_config() {
  echo ""
  info "Add this to ~/.config/zellij/config.kdl (inside keybinds { normal { }):"
  echo ""
  echo '        // Show clipboard as cycling QR stream in a floating pane'
  echo '        bind "Ctrl q" {'
  echo '            Run "sh" "-c" "qr-send" {'
  echo '                floating true'
  echo '                x "15%"'
  echo '                y "5%"'
  echo '                width "70%"'
  echo '                height "90%"'
  echo '                close_on_exit true'
  echo '            }'
  echo '        }'
  echo ""
}

show_helix_config() {
  echo ""
  info "Add this to ~/.config/helix/config.toml under [keys.normal]:"
  echo ""
  echo '# Win/Space+q: send whole buffer as a cycling QR stream in a zellij floating pane'
  echo '"space-q" = ["select_all", ":pipe-to qr-float"]'
  echo ""
}

usage() {
  cat <<EOF
qr-clip installer

Usage: $0 <target>

  sender     Install binaries + scripts for the remote machine (shows QR)
  receiver   Check deps + install scripts for the niri machine (decodes QR)
  both       Install everything

Env: QR_CLIP_DIR   Install prefix (default: ~/.local/bin)
EOF
}

main() {
  local target="${1:-}"
  case "$target" in
    sender)
      install_sender_bins
      install_scripts
      show_zellij_config
      show_helix_config
      info "Done! Sender setup complete."
      ;;
    receiver)
      check_receiver_deps
      install_scripts
      show_niri_config
      info "Done! Receiver setup complete."
      ;;
    both)
      install_sender_bins
      check_receiver_deps
      install_scripts
      show_niri_config
      show_zellij_config
      show_helix_config
      info "Done! Full setup installed."
      ;;
    *)
      usage
      exit 1
      ;;
  esac
}

main "$@"
