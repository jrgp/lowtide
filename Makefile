GO ?= go
PYTHON ?= python3
ADDR ?= 127.0.0.1:8080
DB ?= lowtide.db
FLAGS ?=
DIST := internal/web/dist
CLIENT := $(shell find cmd/client internal/client internal/game internal/protocol internal/scenery -name '*.go' 2>/dev/null)
SERVER := $(shell find cmd/server internal -name '*.go' -o -name '*.html' 2>/dev/null)
# Fonts for the sign-in page, which is shown before the game client loads.
LOGIN_FONTS := $(addprefix $(DIST)/fonts/,Galmuri11.ttf Galmuri11-Bold.ttf Silkscreen-Regular.ttf)
GUIDE := docs/how-to-play.md
GUIDE_IMAGES := $(sort $(shell grep -oE 'screenshots/guide-[a-z-]+\.png' $(GUIDE)))
GUIDE_OUTPUT := $(DIST)/docs.html $(addprefix $(DIST)/guide-images/,$(notdir $(GUIDE_IMAGES)))

.PHONY: all run test assets monster-sprites docs docs-check clean
all: build/lowtide

ART := $(shell find art -type f 2>/dev/null)
CONTENT := $(wildcard internal/game/*.json)
MONSTER_SPRITES := $(wildcard assets/monsters/*.png)
EMBLEMS := $(wildcard assets/emblems/*.png)

$(DIST)/assets/.ready: $(wildcard tools/assetgen/*.py) $(CONTENT) $(ART) $(MONSTER_SPRITES) $(EMBLEMS) LICENSE $(wildcard internal/client/fonts/OFL-*.txt)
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

# The player guide at /docs, illustrated with only the screenshots it references.
$(GUIDE_OUTPUT) &: $(GUIDE) $(addprefix docs/,$(GUIDE_IMAGES)) $(CONTENT) $(wildcard internal/game/*.go) $(wildcard tools/docgen/*.go) $(MONSTER_SPRITES) go.mod go.sum
	mkdir -p $(DIST)
	# docgen runs here, so build it for this machine even when cross-compiling the server.
	GOOS= GOARCH= $(GO) run ./tools/docgen -page $(DIST)/docs.html

$(DIST)/%: web/%
	mkdir -p $(DIST)
	cp $< $@

build/lowtide: $(DIST)/assets/.ready $(GUIDE_OUTPUT) $(DIST)/wasm_exec.js $(DIST)/game.wasm.gz $(DIST)/index.html $(DIST)/style.css $(DIST)/boot.js $(DIST)/sound.js $(LOGIN_FONTS) $(SERVER) $(CONTENT) go.mod go.sum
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

assets: $(DIST)/assets/.ready

clean:
	rm -rf build internal/web/dist
