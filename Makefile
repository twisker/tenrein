BINARY  := tenrein
PKG     := github.com/twisker/tenrein
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
LDFLAGS := -s -w -X $(PKG)/internal/version.Version=$(VERSION) -X $(PKG)/internal/version.Commit=$(COMMIT)

export CGO_ENABLED=0

.PHONY: all build helper tray test vet fmt lint cross clean run-node

all: fmt vet test build

build:
	go build -trimpath -ldflags '$(LDFLAGS)' -o bin/$(BINARY) ./cmd/tenrein
	ln -sf $(BINARY) bin/trn

# Build platform-native tenrein-gui-helper (and macOS menu-bar tenrein-tray).
helper:
	@if [ "$$(uname -s)" = "Darwin" ]; then \
		swiftc -O helpers/macos/main.swift -o bin/tenrein-gui-helper; \
		swiftc -O -framework AppKit helpers/macos/tray.swift -o bin/tenrein-tray; \
	else \
		go build -trimpath -o bin/tenrein-gui-helper ./helpers/linux; \
	fi

tray:
	@if [ "$$(uname -s)" = "Darwin" ]; then \
		swiftc -O -framework AppKit helpers/macos/tray.swift -o bin/tenrein-tray; \
	else \
		echo "Windows uses built-in NotifyIcon; Linux tray helper not required."; \
	fi

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -s -w $(shell find . -name '*.go' -not -path './.git/*')

lint:
	golangci-lint run ./...

# Cross-compile every supported target (static, no cgo).
cross:
	@for t in darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64 windows/arm64; do \
		os=$${t%/*}; arch=$${t#*/}; ext=""; [ $$os = windows ] && ext=".exe"; \
		echo "==> $$os/$$arch"; \
		GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags '$(LDFLAGS)' -o dist/$(BINARY)-$$os-$$arch$$ext ./cmd/tenrein || exit 1; \
	done

# Run a node against an isolated home so development never touches ~/.tenrein.
run-node: build
	TENREIN_HOME=$(CURDIR)/.tenrein-dev ./bin/$(BINARY) node run

clean:
	rm -rf bin dist
