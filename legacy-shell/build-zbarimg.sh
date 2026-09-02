#!/usr/bin/env bash
# Build static musl zbarimg in Alpine Docker
# Run this once to produce a static zbarimg binary
set -euo pipefail

ARCH="${1:-x86_64}"
OUTDIR="$(dirname "$0")/bin"

echo "Building static zbarimg for $ARCH via Alpine Docker..."

docker run --rm --platform "linux/${ARCH}" \
  -v "$OUTDIR:/output" \
  alpine:3.23 sh -c '
    apk add --no-cache \
      build-base \
      autoconf automake libtool pkgconf \
      libpng-dev libjpeg-turbo-dev \
      gtk+3.0-dev \
      python3-dev \
      git

    # clone zbar
    cd /tmp
    git clone --depth 1 --branch 0.23.93 https://github.com/mchehab/zbar.git
    cd zbar

    # fix musl locale issue
    sed -i "317i\\#include <locale.h>" zbarimg/zbarimg.c

    # build
    autoreconf -vfi
    ./configure \
      --disable-video \
      --disable-gtk \
      --disable-qt \
      --disable-python \
      --without-x \
      --enable-static \
      --disable-shared

    make -j"$(nproc)"

    # the binary we want
    strip zbarimg/zbarimg
    cp zbarimg/zbarimg /output/zbarimg
    echo "Done: /output/zbarimg"
'

echo "Built: $OUTDIR/zbarimg"
file "$OUTDIR/zbarimg" 2>/dev/null || true
