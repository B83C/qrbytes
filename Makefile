GO      ?= go
LDFLAGS := -s -w
BUILD   := CGO_ENABLED=0 $(GO) build -trimpath -ldflags='$(LDFLAGS)'
PREFIX  ?= $(HOME)/.local

.PHONY: all test install clean dist

all:
	$(BUILD) -o dist/qr-send ./cmd/qr-send
	$(BUILD) -o dist/qr-recv ./cmd/qr-recv

test:
	$(GO) test ./...

# static binaries for both arches — copy dist/*.<arch> to the target machine
dist:
	@for a in amd64 arm64; do \
		CGO_ENABLED=0 GOOS=linux GOARCH=$$a $(GO) build -trimpath -ldflags='$(LDFLAGS)' -o dist/qr-send.$$a ./cmd/qr-send; \
		CGO_ENABLED=0 GOOS=linux GOARCH=$$a $(GO) build -trimpath -ldflags='$(LDFLAGS)' -o dist/qr-recv.$$a ./cmd/qr-recv; \
	done
	@ls -la dist/

install: all
	install -Dm755 dist/qr-send $(PREFIX)/bin/qr-send
	install -Dm755 dist/qr-recv $(PREFIX)/bin/qr-recv
	@echo "installed to $(PREFIX)/bin"

clean:
	rm -rf dist
