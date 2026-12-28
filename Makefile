GO ?= go
BIN_DIR := bin
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X main.version=$(VERSION)

.PHONY: build build-win build-updater-win test test-race vet clean web

web:
	cd web && npm run build
	cp web/node_modules/hls.js/dist/hls.min.js server/webdist/hls.min.js

build:
	$(GO) build -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/vela-server ./server

build-win:
	GOOS=windows GOARCH=amd64 $(GO) build -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/vela-server.exe ./server

build-updater-win:
	GOOS=windows GOARCH=amd64 $(GO) build -ldflags "-s -w -H=windowsgui" -o $(BIN_DIR)/vela-updater.exe ./updater

test:
	$(GO) test ./core/... ./server/... ./updater/...

test-race:
	$(GO) test -race ./core/... ./server/... ./updater/...

vet:
	$(GO) vet ./core/... ./server/... ./updater/...

clean:
	rm -rf $(BIN_DIR)
