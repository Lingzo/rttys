GOOS ?= linux
GOARCH ?= amd64
CGO_ENABLED ?= 0

DIST_DIR := dist
SERVER_DIR := server
CLIENT_DIR := client
UI_DIR := $(SERVER_DIR)/ui
SERVER_ASSETS_DIR := $(SERVER_DIR)/assets
SERVER_DIST_DIR := $(SERVER_ASSETS_DIR)/dist
UI_BUILD_DIR := $(UI_DIR)/dist

SERVER_VERSION := $(shell awk -F'"' '/const RttysVersion/ { print $$2; exit }' $(SERVER_DIR)/main.go)
CLIENT_VERSION := $(shell awk -F'"' '/const RttyVersion/ { print $$2; exit }' $(CLIENT_DIR)/main.go)
GIT_COMMIT := $(shell git log --pretty=format:'%h' -1)
BUILD_TIME := $(shell date +%FT%T%z)

EXT :=
ifeq ($(GOOS),windows)
	EXT := .exe
endif

SERVER_BIN := $(DIST_DIR)/rttys$(EXT)
CLIENT_BIN := $(DIST_DIR)/rtty$(EXT)
SERVER_LDFLAGS := -s -w -X main.GitCommit=$(GIT_COMMIT) -X main.BuildTime=$(BUILD_TIME)
CLIENT_LDFLAGS := -s -w -X main.GitCommit=$(GIT_COMMIT) -X main.BuildTime=$(BUILD_TIME)

.PHONY: all ui server client release clean \
	server-linux-amd64 server-linux-arm64 server-windows-amd64 \
	client-linux-amd64 client-linux-arm64 client-windows-amd64

all: client server

$(DIST_DIR):
	mkdir -p $(DIST_DIR)

ui:
	npm --prefix $(UI_DIR) install
	rm -rf $(SERVER_DIST_DIR) $(UI_BUILD_DIR)
	npm --prefix $(UI_DIR) run build
	mv $(UI_BUILD_DIR) $(SERVER_ASSETS_DIR)/

server: ui | $(DIST_DIR)
	@test -d $(SERVER_DIST_DIR) || { echo 'Please build ui first'; exit 1; }
	cd $(SERVER_DIR) && GOOS=$(GOOS) GOARCH=$(GOARCH) CGO_ENABLED=$(CGO_ENABLED) go build -ldflags="$(SERVER_LDFLAGS)" -o ../$(SERVER_BIN) .
	cp $(SERVER_DIR)/rttys.conf $(DIST_DIR)/

client: | $(DIST_DIR)
	cd $(CLIENT_DIR) && GOOS=$(GOOS) GOARCH=$(GOARCH) CGO_ENABLED=$(CGO_ENABLED) go build -ldflags="$(CLIENT_LDFLAGS)" -o ../$(CLIENT_BIN) .
	mkdir -p $(DIST_DIR)/clients
	cp $(CLIENT_BIN) $(DIST_DIR)/clients/rtty-$(GOOS)-$(GOARCH)$(EXT)
	cp $(CLIENT_DIR)/rtty.conf $(DIST_DIR)/

release: ui | $(DIST_DIR)
	@set -e; out="$(DIST_DIR)/release/v$(SERVER_VERSION)"; mkdir -p "$$out"; \
	for target in linux-amd64 linux-arm64 windows-amd64; do \
		$(MAKE) client GOOS="$${target%-*}" GOARCH="$${target##*-}"; \
	done; \
	cp $(DIST_DIR)/clients/rtty-linux-amd64 $(DIST_DIR)/rtty; \
	for target in linux-amd64 linux-arm64 windows-amd64; do \
		(cd $(SERVER_DIR) && BUNDLE_CLIENTS=1 COMPRESS=1 ./build.sh "$${target%-*}" "$${target##*-}"); \
		mv "$(SERVER_DIR)/rttys-$(SERVER_VERSION)-$$target.tar.bz2" "$$out/"; \
	done; \
	(cd "$$out" && sha256sum rttys-$(SERVER_VERSION)-*.tar.bz2 > SHA256SUMS)

server-linux-amd64:
	$(MAKE) server GOOS=linux GOARCH=amd64

server-linux-arm64:
	$(MAKE) server GOOS=linux GOARCH=arm64

server-windows-amd64:
	$(MAKE) server GOOS=windows GOARCH=amd64

client-linux-amd64:
	$(MAKE) client GOOS=linux GOARCH=amd64

client-linux-arm64:
	$(MAKE) client GOOS=linux GOARCH=arm64

client-windows-amd64:
	$(MAKE) client GOOS=windows GOARCH=amd64

clean:
	rm -rf $(DIST_DIR) $(UI_BUILD_DIR) $(SERVER_DIST_DIR)
