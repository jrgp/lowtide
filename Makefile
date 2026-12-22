GO ?= go
PYTHON ?= python3
ADDR ?= 127.0.0.1:8080
DB ?= lowtide.db
FLAGS ?=
DIST := internal/web/dist
CLIENT := $(shell find cmd/client internal/client internal/game internal/protocol -name '*.go' 2>/dev/null)
SERVER := $(shell find cmd/server internal -name '*.go' -o -name '*.html' 2>/dev/null)
# Fonts for the sign-in page, which is shown before the game client loads.
LOGIN_FONTS := $(addprefix $(DIST)/fonts/,Galmuri11.ttf Galmuri11-Bold.ttf Silkscreen-Regular.ttf)

.PHONY: all run test assets docs docs-check clean
all: build/lowtide

ART := $(shell find art -type f 2>/dev/null)
CONTENT := $(wildcard internal/game/*.json)

$(DIST)/assets/.ready: $(wildcard tools/assetgen/*.py) $(CONTENT) $(ART) LICENSE $(wildcard internal/client/fonts/OFL-*.txt)
	rm -rf $(DIST)/assets
	$(PYTHON) tools/assetgen/generate.py $(DIST)/assets
	touch $@

$(DIST)/game.wasm: $(CLIENT) $(CONTENT) go.mod go.sum
	mkdir -p $(DIST)
	GOOS=js GOARCH=wasm $(GO) build -trimpath -ldflags="-s -w" -o $@ ./cmd/client

$(DIST)/game.wasm.gz: $(DIST)/game.wasm
	gzip -nc $< > $@

$(DIST)/wasm_exec.js: $(DIST)/game.wasm
	cp "$$($(GO) env GOROOT)/lib/wasm/wasm_exec.js" $@

$(DIST)/fonts/%.ttf: internal/client/fonts/%.ttf
	mkdir -p $(DIST)/fonts
	cp $< $@

$(DIST)/%: web/%
	mkdir -p $(DIST)
	cp $< $@

build/lowtide: $(DIST)/assets/.ready $(DIST)/wasm_exec.js $(DIST)/game.wasm.gz $(DIST)/index.html $(DIST)/style.css $(DIST)/boot.js $(LOGIN_FONTS) $(SERVER) $(CONTENT) go.mod go.sum
	mkdir -p build
	$(GO) build -trimpath -o $@ ./cmd/server

run: build/lowtide
	./build/lowtide -addr "$(ADDR)" -db "$(DB)" $(FLAGS)

test: build/lowtide docs-check
	$(GO) test -race ./...

# Generated documentation (MONSTERS.md and its sprites) comes from the game content.
docs: $(DIST)/assets/.ready
	$(GO) run ./tools/docgen -assets $(DIST)/assets

docs-check: $(DIST)/assets/.ready
	$(GO) run ./tools/docgen -assets $(DIST)/assets -check

assets: $(DIST)/assets/.ready

clean:
	rm -rf build internal/web/dist
