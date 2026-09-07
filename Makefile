GO      ?= go
LDFLAGS := -s -w
BUILD   := CGO_ENABLED=0 $(GO) build -trimpath -ldflags='$(LDFLAGS)'
PREFIX  ?= $(HOME)/.local

# platform matrix for `dist` / `archive`
PLATFORMS := linux/amd64 linux/arm64 windows/amd64 windows/arm64 darwin/amd64 darwin/arm64

.PHONY: all test install clean dist archive

all:
	$(BUILD) -o dist/qr-send ./cmd/qr-send
	$(BUILD) -o dist/qr-recv ./cmd/qr-recv

test:
	$(GO) test ./...

# per-platform static binaries in dist/
dist:
	@for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; ext=; [ "$$os" = windows ] && ext=.exe; \
		for cmd in qr-send qr-recv; do \
			echo "  $$os/$$arch  $$cmd"; \
			CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch $(GO) build -trimpath -ldflags='$(LDFLAGS)' \
				-o dist/$$cmd.$$os-$$arch$$ext ./cmd/$$cmd; \
		done; \
	done
	@ls -la dist/

install: all
	install -Dm755 dist/qr-send $(PREFIX)/bin/qr-send
	install -Dm755 dist/qr-recv $(PREFIX)/bin/qr-recv
	@echo "installed to $(PREFIX)/bin"

# qr-clip.tar.gz — self-contained offline install bundle (no source, no go)
archive: dist
	rm -rf build && mkdir -p build/qr-clip/dist
	cp install.sh install.ps1 README.md build/qr-clip/
	cp dist/qr-send.* dist/qr-recv.* build/qr-clip/dist/
	rm -f build/qr-clip/dist/qr-send build/qr-clip/dist/qr-recv
	tar czf qr-clip.tar.gz -C build qr-clip
	rm -rf build
	@echo "wrote $(CURDIR)/qr-clip.tar.gz"

clean:
	rm -rf dist build qr-clip.tar.gz
