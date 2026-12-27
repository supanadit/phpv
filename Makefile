# PHPV — PHP Version Manager
#
# Usage:
#   make            Build the phpv binary into ./bin/phpv
#   make build      Same as `make` (alias)
#   make install    Build and install into $$PHPV_ROOT/bin/phpv
#                   (defaults PHPV_ROOT to $HOME/.phpv)
#   make clean      Remove build artifacts
#   make test       Run the test suite
#   make test-race  Run the test suite with the race detector
#   make vet        Run go vet
#
# Overrides:
#   make install PHPV_ROOT=/custom/root        -> /custom/root/bin/phpv
#   make build BIN=/custom/phpv                 -> /custom/phpv
#   VERSION=1.2.3 make build                   -> bake version 1.2.3 into the binary

# --- Configuration -----------------------------------------------------------

# Package that holds the Version var, injected via -ldflags.
VERSION_PKG := main

ifeq ($(OS),Windows_NT)
VERSION := $(shell git describe --tags --always --dirty 2>nul)
ifeq ($(VERSION),)
VERSION := dev
endif
BIN := bin/phpv.exe
PHPV_ROOT ?= $(USERPROFILE)/.phpv
INSTALL_BIN := $(PHPV_ROOT)/bin/phpv.exe
GO ?= go
MKDIR_BIN := if not exist "$(subst /,\,$(dir $(BIN)))" mkdir "$(subst /,\,$(dir $(BIN)))"
MKDIR_INSTALL := if not exist "$(subst /,\,$(dir $(INSTALL_BIN)))" mkdir "$(subst /,\,$(dir $(INSTALL_BIN)))"
INSTALL_CMD := copy /Y "$(subst /,\,$(BIN))" "$(subst /,\,$(INSTALL_BIN))" >nul
POST_INSTALL_CMD := powershell -NoProfile -ExecutionPolicy Bypass -File install.ps1 -SkipBuild
CLEAN_CMD := if exist bin rmdir /S /Q bin
else
# Default to the nearest git tag; fall back to a short SHA, then "dev".
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

# Local build output (for `make` / `make build`).
BIN := bin/phpv

# Install destination. PHPV_ROOT defaults to $HOME/.phpv like install.sh.
PHPV_ROOT ?= $(HOME)/.phpv
INSTALL_BIN := $(PHPV_ROOT)/bin/phpv

# Go command. Respects PATH; falls back to common install locations if missing.
GO ?= $(shell command -v go 2>/dev/null || echo /usr/local/go/bin/go)
MKDIR_BIN := mkdir -p $(dir $(BIN))
MKDIR_INSTALL := mkdir -p $(dir $(INSTALL_BIN))
INSTALL_CMD := install -m 0755 $(BIN) $(INSTALL_BIN)
CLEAN_CMD := rm -rf bin
endif

LDFLAGS := -ldflags "-X $(VERSION_PKG).version=$(VERSION)"

# --- Targets -----------------------------------------------------------------

.PHONY: all build install clean test test-race vet

all: build

build:
	@$(MKDIR_BIN)
	@echo "==> Building phpv $(VERSION)"
	$(GO) build $(LDFLAGS) -o $(BIN) ./app/main.go
	@echo "✓ Built $(BIN)"

install: build
	@$(MKDIR_INSTALL)
	@echo "==> Installing to $(INSTALL_BIN)"
	@$(INSTALL_CMD)
ifdef POST_INSTALL_CMD
	@$(POST_INSTALL_CMD)
endif
	@echo "✓ Installed phpv $(VERSION) to $(INSTALL_BIN)"
	@echo "    (PHPV_ROOT=$(PHPV_ROOT))"

clean:
	@$(CLEAN_CMD)
	@echo "✓ Cleaned build artifacts"

test:
	$(GO) test ./...

test-race:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...
