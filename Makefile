ROOT_DIR := $(abspath $(dir $(firstword $(MAKEFILE_LIST))))
BIN_NAME := progress-bar-3000
BIN_PATH := $(ROOT_DIR)/$(BIN_NAME)

export GOCACHE    := $(ROOT_DIR)/.gocache
export GOMODCACHE := $(ROOT_DIR)/.gomodcache

GO ?= go

# the tag a build came from, e.g. v0.6.3 or v0.6.2-1-gabc1234-dirty.
VERSION ?= $(shell git -C $(ROOT_DIR) describe --tags --dirty --always 2>/dev/null)
LDFLAGS  := -X progress-bar-3000/internal/cli.version=$(VERSION)

.PHONY: all build test vet tidy smoke run clean help

all: build test

build:
	$(GO) build -ldflags "$(LDFLAGS)" -o $(BIN_PATH) .

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

tidy:
	$(GO) mod tidy

smoke: build
	./scripts/smoke.sh

run: build
	$(BIN_PATH)

clean:
	rm -f $(BIN_PATH)

help:
	@echo "targets:"
	@echo "  build  - compile binary at the repo root"
	@echo "  test   - run the go test suite"
	@echo "  vet    - run go vet"
	@echo "  tidy   - run go mod tidy"
	@echo "  smoke  - build and run scripts/smoke.sh"
	@echo "  run    - build and run the binary"
	@echo "  clean  - remove the built binary"
