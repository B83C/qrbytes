GO      ?= go
LDFLAGS := -s -w
BUILD   := CGO_ENABLED=0 $(GO) build -trimpath -ldflags='$(LDFLAGS)'
PREFIX  ?= $(HOME)/.local

.PHONY: all test install clean dist archive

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

# qr-clip.tar.gz — self-contained offline install bundle (no source, no go)
archive: dist
	rm -rf build && mkdir -p build/qr-clip/dist
	cp install.sh README.md build/qr-clip/
	cp dist/qr-send.amd64 dist/qr-send.arm64 dist/qr-recv.amd64 dist/qr-recv.arm64 build/qr-clip/dist/
	tar czf qr-clip.tar.gz -C build qr-clip
	rm -rf build
	@echo "wrote $(CURDIR)/qr-clip.tar.gz"
	@echo "on the target:  tar xzf qr-clip.tar.gz && cd qr-clip && ./install.sh sender"

clean:
	rm -rf dist build qr-clip.tar.gz
