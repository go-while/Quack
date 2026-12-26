VERSION ?= $(or $(shell git rev-parse --short HEAD 2>/dev/null),dev)
VERSION := $(VERSION)

# Building quack restarts open windows, so build the helpers they start first.
.PHONY: all FORCE
all: quack-lsp quack-ext quack

# Relink after a commit even when no source file changed.
ifneq ($(shell ./quack -version 2>/dev/null),Quack $(VERSION))
quack: FORCE
endif

ifeq ($(shell uname -s),Linux)
# Prefer the distribution SDL3. Ubuntu 24.04 and release builders can
# use a pinned shared library local to this checkout.
.PHONY: sdl3
sdl3: .sdl3/lib/libSDL3.so.0

.sdl3/lib/libSDL3.so.0: scripts/build-sdl3.sh
	sh $<

ifeq ($(shell pkg-config --exists sdl3 && echo yes),)
export PKG_CONFIG_PATH := $(CURDIR)/.sdl3/lib/pkgconfig:$(PKG_CONFIG_PATH)
quack test: .sdl3/lib/libSDL3.so.0
else
SDL3_FLAGS := -tags=sdl3pkgconfig
# Include nonstandard prefixes in both the runtime path and cgo's cache key.
ifneq ($(shell pkg-config --libs-only-L sdl3),)
quack test: export CGO_LDFLAGS := $(shell go env CGO_LDFLAGS) -Wl,-rpath,$(shell pkg-config --variable=libdir sdl3)
endif
endif
endif

quack-lsp: $(wildcard cmd/quack-lsp/*.go internal/lspbridge/*.go internal/markdown/*.go) go.mod Makefile
	go build -trimpath -ldflags="-s -w" -o quack-lsp ./cmd/quack-lsp

quack-ext: $(wildcard cmd/quack-ext/*.go cmd/quack-ext/*.js internal/extbridge/*.go internal/lspbridge/*.go internal/markdown/*.go internal/readme/*.go internal/registry/*.go extensions/sdk/*) $(shell find extensions/sdk/template -type f) go.mod go.sum Makefile
	go build -trimpath -ldflags="-s -w" -o quack-ext ./cmd/quack-ext

quack: $(wildcard internal/lspbridge/*.go internal/extbridge/*.go internal/registry/*.go cmd/quack/*.go cmd/quack/*.h cmd/quack/*.c cmd/quack/*.m) cmd/quack/ssh.py cmd/quack/tips.txt go.mod go.sum Makefile \
		cmd/quack/share/applications/quack.desktop assets/icons/quack/icons.go assets/icons/quack/in-app/welcome.png $(wildcard assets/icons/quack/linux/hicolor/*/apps/quack.*)
	go build $(SDL3_FLAGS) -trimpath -ldflags="-s -w -X main.appVersion=$(VERSION)" -o quack ./cmd/quack
	-@./quack -restart

.PHONY: install-desktop test types
install-desktop: quack
	./quack -install-desktop

# Check the types of extensions with TypeScript. This needs bun.
types:
	cd extensions && bun install --frozen-lockfile && bun run types

# Split cmd/quack's tests between processes. Go cannot tell which files those
# read, so do not cache the result. An empty value uses one process.
QUACK_TEST_JOBS ?= auto

test:
	QUACK_TEST_JOBS=$(QUACK_TEST_JOBS) go test $(SDL3_FLAGS) -race -count=1 ./...
	go vet $(SDL3_FLAGS) ./...
ifeq ($(shell uname -s),Linux)
	@set -e; check=$$(mktemp); trap 'rm -f "$$check"' EXIT; \
		$(CC) -o "$$check" cmd/quack/testdata/scroll_x11.c -Wl,-rpath,"$$(pkg-config --variable=libdir sdl3)" \
			$$(pkg-config --cflags --libs sdl3 gl xi xext x11); \
		"$$check"
endif
