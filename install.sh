#!/usr/bin/env bash
# qr-clip installer
#
#   ./install.sh            # install both binaries (default)
#   ./install.sh sender     # just qr-send  (the machine that shows QR codes)
#   ./install.sh receiver   # just qr-recv  (the machine that screenshots them)
#
# Builds from source if `go` is on PATH, otherwise installs a prebuilt binary
# from dist/ (make one with `make dist` on a build box and copy dist/ across).
#
# Env: PREFIX (install prefix, default ~/.local) · GOARCH (prebuilt arch override)
set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
PREFIX="${PREFIX:-$HOME/.local}"
BINDIR="$PREFIX/bin"

grn=$'\033[0;32m'; yel=$'\033[1;33m'; red=$'\033[0;31m'; nc=$'\033[0m'
info(){ printf '%s[+]%s %s\n' "$grn" "$nc" "$*"; }
warn(){ printf '%s[!]%s %s\n' "$yel" "$nc" "$*"; }
die(){  printf '%s[x]%s %s\n' "$red" "$nc" "$*" >&2; exit 1; }

host_arch() {
  case "$(uname -m)" in
    x86_64|amd64)  echo amd64 ;;
    aarch64|arm64) echo arm64 ;;
    *)             echo "$(uname -m)" ;;
  esac
}

install_bin() { # $1 = qr-send | qr-recv
  local name="$1" out="$BINDIR/$1"
  mkdir -p "$BINDIR"
  if command -v go >/dev/null 2>&1; then
    info "building $name"
    ( cd "$HERE" && CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o "$out" "./cmd/$name" )
  else
    local pre="$HERE/dist/$name.${GOARCH:-$(host_arch)}"
    [ -x "$pre" ] || pre="$HERE/dist/$name"
    [ -x "$pre" ] || die "no go toolchain and no prebuilt $HERE/dist/$name.* — run 'make dist' elsewhere and copy dist/ here"
    info "installing prebuilt $(basename "$pre")"
    install -Dm755 "$pre" "$out"
  fi
  info "  $out"
}

check_receiver_deps() {
  local miss=()
  for c in grim wl-copy; do command -v "$c" >/dev/null 2>&1 || miss+=("$c"); done
  if [ "${#miss[@]}" -gt 0 ]; then
    warn "receiver needs: ${miss[*]}"
    echo "      Arch:   sudo pacman -S grim wl-clipboard"
    echo "      Debian: sudo apt install grim wl-clipboard"
    echo "      Fedora: sudo dnf install grim wl-clipboard"
  else
    info "receiver deps OK (grim, wl-copy)"
  fi
  command -v dms >/dev/null 2>&1 || warn "dms not found — desktop notifications will be skipped (optional)"
}

keybind_hints() {
  cat <<EOF

${grn}Add these keybinds:${nc}

  helix  ~/.config/helix/config.toml   [keys.normal]
    "space-q" = ["select_all", ":pipe-to qr-send -float"]

  niri   ~/.config/niri/config.kdl     binds { }
    Mod+Period { spawn "qr-recv"; }

  zellij ~/.config/zellij/config.kdl   keybinds { normal { } }   (optional, sends clipboard)
    bind "Ctrl q" { Run "qr-send" { floating true; x "15%"; y "5%"; width "70%"; height "90%"; close_on_exit true } }
EOF
}

path_hint() {
  case ":$PATH:" in
    *":$BINDIR:"*) ;;
    *) warn "$BINDIR is not on your PATH — add it to your shell profile" ;;
  esac
}

target="${1:-both}"
case "$target" in
  sender)   install_bin qr-send ;;
  receiver) install_bin qr-recv; check_receiver_deps ;;
  both)     install_bin qr-send; install_bin qr-recv; check_receiver_deps ;;
  -h|--help) sed -n '2,10p' "$0"; exit 0 ;;
  *)        die "unknown target '$target' (use: sender | receiver | both)" ;;
esac

keybind_hints
path_hint
info "done — try:  qr-send --help   /   qr-recv --help"
