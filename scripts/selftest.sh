#!/usr/bin/env bash
# End-to-end self test: open qr-send in a real terminal window, run qr-recv
# against the live screen, diff the clipboard against the input.
#
#   scripts/selftest.sh [bytes]        # random text payload of N bytes (default 4000)
#   scripts/selftest.sh path/to/file   # send a real file (checks the extracted copy)
#
# Needs: a running Wayland compositor, `foot` (or set TERM_CMD), grim, wl-clipboard.
set -euo pipefail

HERE="$(cd "$(dirname "$0")/.." && pwd)"
find_bin() { [ -x "$HERE/dist/$1" ] && echo "$HERE/dist/$1" || command -v "$1"; }
QR_SEND="${QR_SEND:-$(find_bin qr-send)}"
QR_RECV="${QR_RECV:-$(find_bin qr-recv)}"
[ -x "$QR_SEND"  ] && [ -x "$QR_RECV" ] || { echo "build/install first: make  (or ./install.sh)"; exit 1; }

IN="$(mktemp /tmp/qrc-selftest-in.XXXXXX)"
OUT="$(mktemp /tmp/qrc-selftest-out.XXXXXX)"
OUTDIR="$(mktemp -d /tmp/qrc-selftest-out.XXXXXX)"
trap 'rm -rf "$IN" "$OUT" "$OUTDIR"' EXIT

MODE=text
if [ "${1:-}" ] && [ -f "$1" ]; then
  cp "$1" "$IN"; MODE=file; SRC="$1"; SENDNAME="$(basename "$1")"
else
  n="${1:-4000}"
  { head -c "$n" /dev/urandom | base64 -w0; printf '\ntail line 日本語 🎌\n'; } > "$IN"
fi
echo "input: $(wc -c < "$IN") bytes  ($(sha256sum < "$IN" | cut -c1-16))  mode=$MODE"

printf 'qrc-selftest-sentinel-%s' "$RANDOM$RANDOM" | wl-copy

TERM_CMD="${TERM_CMD:-foot --font=monospace:size=7 --title=qrc-selftest --window-size-chars=230x92}"

if [ "$MODE" = file ]; then
  SEND_ARGS="'$SRC'"
else
  SEND_ARGS="-file '$IN'"
fi
# exec so the terminal's direct child IS qr-send — killing the window kills it
setsid $TERM_CMD sh -c "exec '$QR_SEND' $SEND_ARGS" -gui &
WIN_PGID=$!
cleanup_win() { kill -- "-$WIN_PGID" 2>/dev/null || true; }
trap 'cleanup_win; rm -f "$IN" "$OUT"' EXIT

echo "sender window up (grid auto-fits terminal). giving it 4s to render…"
sleep 4

echo "running qr-recv against the live screen…"
set +e
QR_NOQR="${QR_NOQR:-20}" QR_TIMEOUT="${QR_TIMEOUT:-120}" "$QR_RECV" -out "$OUTDIR"
RC=$?
set -e

cleanup_win
sleep 0.3

echo "----"
if [ "$RC" -ne 0 ]; then
  echo "FAIL: qr-recv exited $RC"
  exit 1
fi

if [ "$MODE" = file ]; then
  if cmp -s "$SRC" "$OUTDIR/$SENDNAME"; then
    echo "PASS: extracted file matches input ($(wc -c < "$OUTDIR/$SENDNAME") bytes)"
  else
    echo "FAIL: $OUTDIR/$SENDNAME differs from $SRC"
    exit 1
  fi
else
  wl-paste --no-newline > "$OUT" || true
  # wl-paste drops one trailing newline; compare accordingly
  if diff <(cat "$IN") <(printf '%s\n' "$(cat "$OUT")") >/dev/null 2>&1 \
     || cmp -s "$IN" "$OUT"; then
    echo "PASS: clipboard matches input ($(wc -c < "$OUT") bytes)"
  else
    echo "FAIL: clipboard differs"
    echo "  in  tail: $(tail -c 40 "$IN"  | xxd | tail -1)"
    echo "  out tail: $(tail -c 40 "$OUT" | xxd | tail -1)"
    exit 1
  fi
fi
