GO ?= go
PYTHON ?= python3
ADDR ?= 127.0.0.1:8080
DB ?= lowtide.db
FLAGS ?=
# Brotli quality for game.wasm.br. 11 takes about 30 s but sends about 13% less than 9;
# lower it for faster local rebuilds.
BROTLI_QUALITY ?= 11
DIST := internal/web/dist
CLIENT := $(shell find cmd/client internal/client internal/game internal/protocol internal/scenery -name '*.go' 2>/dev/null)
SERVER := $(shell find cmd/server internal -name '*.go' -o -name '*.html' 2>/dev/null)
# Fonts for the sign-in page, which is shown before the game client loads.
LOGIN_FONTS := $(addprefix $(DIST)/fonts/,Galmuri11.ttf Galmuri11-Bold.ttf Silkscreen-Regular.ttf)
# The sign-in page's scenery and icons, the gameplay screenshots it shows, and its link preview image.
LANDING_SHOTS := $(wildcard docs/screenshots/landing-*.png docs/screenshots/landing-*.mp4)
GUIDE := docs/how-to-play.md
GUIDE_IMAGES := $(sort $(shell grep -oE 'screenshots/guide-[a-z-]+\.png' $(GUIDE)))
GUIDE_OUTPUT := $(DIST)/docs.html $(addprefix $(DIST)/guide-images/,$(notdir $(GUIDE_IMAGES)))

.PHONY: all run test assets monster-sprites trailer docs docs-check clean
# A failed or interrupted step never leaves a partial file that looks up to date.
.DELETE_ON_ERROR:
all: build/lowtide

ART := $(shell find art -type f 2>/dev/null)
CONTENT := $(wildcard internal/game/*.json)
MONSTER_SPRITES := $(wildcard assets/monsters/*.png)
EMBLEMS := $(wildcard assets/emblems/*.png)

$(DIST)/assets/.ready: $(wildcard tools/assetgen/*.py) $(CONTENT) $(ART) $(MONSTER_SPRITES) $(EMBLEMS) LICENSE $(wildcard internal/client/fonts/OFL-*.txt)
	rm -rf $(DIST)/assets
	$(PYTHON) tools/assetgen/generate.py $(DIST)/assets
	touch $@

$(DIST)/landing/.ready: tools/assetgen/landing.py tools/assetgen/lpc.py $(DIST)/assets/.ready $(LANDING_SHOTS) internal/client/fonts/Silkscreen-Regular.ttf
	rm -rf $(DIST)/landing
	$(PYTHON) tools/assetgen/landing.py $(DIST)/assets docs/screenshots $(DIST)/landing
	cp $(LANDING_SHOTS) $(DIST)/landing/
	touch $@

$(DIST)/game.wasm: $(CLIENT) $(CONTENT) go.mod go.sum
	mkdir -p $(DIST)
	GOOS=js GOARCH=wasm $(GO) build -trimpath -ldflags="-s -w" -o $@ ./cmd/client

# The server sends whichever encoding the browser accepts. Both are made from, and checked
# against, this exact binary, and are rebuilt whenever it changes.
$(DIST)/game.wasm.gz: $(DIST)/game.wasm
	gzip -nc $< > $@
	gzip -dc $@ | cmp - $<

# A 16 MB window (-w 24) is the largest that browsers decode. -n stamps the file with
# the time it was made, not the binary's, so Make sees it as new.
$(DIST)/game.wasm.br: $(DIST)/game.wasm
	brotli -fn -q $(BROTLI_QUALITY) -w 24 -o $@ $<
	brotli -dc $@ | cmp - $<

$(DIST)/wasm_exec.js: $(DIST)/game.wasm
	cp "$$($(GO) env GOROOT)/lib/wasm/wasm_exec.js" $@

$(DIST)/fonts/%.ttf: internal/client/fonts/%.ttf
	mkdir -p $(DIST)/fonts
	cp $< $@

# The player guide at /docs, illustrated with only the screenshots it references.
$(GUIDE_OUTPUT) &: $(GUIDE) $(addprefix docs/,$(GUIDE_IMAGES)) $(CONTENT) $(wildcard internal/game/*.go) $(wildcard tools/docgen/*.go) $(MONSTER_SPRITES) go.mod go.sum
	mkdir -p $(DIST)
	# docgen runs here, so build it for this machine even when cross-compiling the server.
	GOOS= GOARCH= $(GO) run ./tools/docgen -page $(DIST)/docs.html

$(DIST)/%: web/%
	mkdir -p $(DIST)
	cp $< $@

build/lowtide: $(DIST)/assets/.ready $(DIST)/landing/.ready $(GUIDE_OUTPUT) $(DIST)/wasm_exec.js $(DIST)/game.wasm.gz $(DIST)/game.wasm.br $(DIST)/index.html $(DIST)/style.css $(DIST)/boot.js $(DIST)/sound.js $(LOGIN_FONTS) $(SERVER) $(CONTENT) go.mod go.sum
	mkdir -p build
	$(GO) build -trimpath -o $@ ./cmd/server

run: build/lowtide
	./build/lowtide -addr "$(ADDR)" -db "$(DB)" $(FLAGS)

test: build/lowtide docs-check
	$(GO) test -race ./...

# Generated documentation (MONSTERS.md) comes from the game content and assets/monsters.
docs:
	$(GO) run ./tools/docgen

docs-check:
	$(GO) run ./tools/docgen -check

# Redraw the committed monster sprites from tools/assetgen after changing their drawings.
monster-sprites:
	$(PYTHON) tools/assetgen/generate.py --draw-monsters

# Re-record the sign-in page's gameplay trailer and poster from the compiled game. Needs
# Playwright's Chromium, FFmpeg with libx264 or libopenh264, and oxipng; see ARCHITECTURE.md.
trailer: build/lowtide
	$(PYTHON) tools/trailer.py

assets: $(DIST)/assets/.ready

clean:
	rm -rf build internal/web/dist
