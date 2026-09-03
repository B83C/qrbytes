#!/usr/bin/env bash
# qr-clip installer
#
#   ./install.sh sender     # remote machine — shows the QR stream
#   ./install.sh receiver   # niri machine  — decodes it
#   ./install.sh both
#
# Builds from source when `go` is available, otherwise installs a prebuilt
# binary from dist/ (run `make dist` on a build box, copy the repo or just the
# dist/ files across). Env: PREFIX (default ~/.local), GOARCH override for dist.
set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
PREFIX="${PREFIX:-$HOME/.local}"
BINDIR="$PREFIX/bin"

RED=$'\033[0;31m'; GRN=$'\033[0;32m'; YEL=$'\033[1;33m'; NC=$'\033[0m'
info(){ printf '%s[+]%s %s\n' "$GRN" "$NC" "$*"; }
warn(){ printf '%s[!]%s %s\n' "$YEL" "$NC" "$*"; }
err(){  printf '%s[x]%s %s\n' "$RED" "$NC" "$*" >&2; }

arch() {
  case "$(uname -m)" in
    x86_64|amd64) echo amd64 ;;
    aarch64|arm64) echo arm64 ;;
    *) echo "$(uname -m)" ;;
  esac
}

# install_bin <name>: build it, or fall back to dist/<name>.<arch>
install_bin() {
  local name="$1" out="$BINDIR/$1"
  mkdir -p "$BINDIR"
  if command -v go >/dev/null 2>&1; then
    info "building $name"
    ( cd "$HERE" && CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o "$out" "./cmd/$name" )
  else
    local a; a="${GOARCH:-$(arch)}"
    local pre="$HERE/dist/$name.$a"
    [ -x "$pre" ] || pre="$HERE/dist/$name"          # generic name too
    if [ ! -x "$pre" ]; then
      err "no go toolchain and no prebuilt binary ($HERE/dist/$name.$a)"
      err "run 'make dist' on a machine with go, then copy dist/ here"
      exit 1
    fi
    info "installing prebuilt $(basename "$pre")"
    install -Dm755 "$pre" "$out"
  fi
  info "  -> $out"
}

check_receiver_deps() {
  local miss=()
  for c in grim wl-copy; do command -v "$c" >/dev/null 2>&1 || miss+=("$c"); done
  if [ "${#miss[@]}" -gt 0 ]; then
    warn "missing (required): ${miss[*]}"
    echo "    Arch:   sudo pacman -S grim wl-clipboard"
    echo "    Debian: sudo apt install grim wl-clipboard"
    echo "    Fedora: sudo dnf install grim wl-clipboard"
  else
    info "receiver deps OK (grim, wl-copy)"
  fi
  command -v dms >/dev/null 2>&1 || warn "dms not found — notifications disabled (optional)"
}

show_helix() {
  cat <<'EOF'

  ~/.config/helix/config.toml  under [keys.normal]:

    "space-q" = ["select_all", ":pipe-to qr-send -float"]
EOF
}

show_zellij() {
  cat <<'EOF'

  ~/.config/zellij/config.kdl  inside keybinds { normal { } }:

    bind "Ctrl q" {
        Run "qr-send" {
            floating true
            x "15%"; y "5%"; width "70%"; height "90%"
            close_on_exit true
        }
    }
EOF
}

show_niri() {
  cat <<'EOF'

  ~/.config/niri/config.kdl  inside binds { }:

    Mod+Period { spawn "qr-recv"; }
EOF
}

path_hint() {
  case ":$PATH:" in
    *":$BINDIR:"*) ;;
    *) warn "$BINDIR is not on PATH — add it to your shell profile" ;;
  esac
}

main() {
  case "${1:-}" in
    sender)
      install_bin qr-send
      show_helix; show_zellij
      path_hint
      info "sender ready"
      ;;
    receiver)
      install_bin qr-recv
      check_receiver_deps
      show_niri
      path_hint
      info "receiver ready"
      ;;
    both)
      install_bin qr-send
      install_bin qr-recv
      check_receiver_deps
      show_helix; show_zellij; show_niri
      path_hint
      info "done"
      ;;
    *)
      echo "usage: $0 {sender|receiver|both}"
      exit 1
      ;;
  esac
}

main "$@"
