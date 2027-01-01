package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"lowtide/internal/game"
	"lowtide/internal/scenery"
)

func TestMonsterArtwork(t *testing.T) {
	h, err := Handler()
	require.NoError(t, err)
	seen := map[[32]byte]bool{}
	for i := range game.Dex {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/assets/beast-%d.png", i), nil))
		require.Equal(t, http.StatusOK, w.Code)
		hash := sha256.Sum256(w.Body.Bytes())
		require.False(t, seen[hash], game.Dex[i].Name)
		seen[hash] = true
		image, err := png.Decode(w.Body)
		require.NoError(t, err)
		require.Equal(t, 64, image.Bounds().Dx())
		require.Equal(t, 56, image.Bounds().Dy())
		_, _, _, alpha := image.At(0, 0).RGBA()
		require.Zero(t, alpha)
	}
}

func TestAppearanceArtwork(t *testing.T) {
	h, err := Handler()
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(game.Looks), 24)
	ids := map[int]bool{}
	artwork := map[[32]byte]bool{}
	for _, look := range game.Looks {
		require.NotZero(t, look.ID)
		require.False(t, ids[look.ID])
		ids[look.ID] = true
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/assets/"+look.Sheet, nil))
		require.Equal(t, http.StatusOK, w.Code)
		hash := sha256.Sum256(w.Body.Bytes())
		require.False(t, artwork[hash], look.Name)
		artwork[hash] = true
		image, err := png.Decode(w.Body)
		require.NoError(t, err)
		require.Equal(t, 640, image.Bounds().Dx())
		require.Equal(t, 256, image.Bounds().Dy())
	}
}

func TestExpandedGymLeaderArtwork(t *testing.T) {
	h, err := Handler()
	require.NoError(t, err)
	seen := map[[32]byte]bool{}
	for _, mapID := range []int{22, 23, 24, 25} {
		leader := game.World[mapID].NPCs[1]
		require.GreaterOrEqual(t, leader.Look, 18)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/assets/person-%d.png", leader.Look), nil))
		require.Equal(t, http.StatusOK, w.Code, leader.Name)
		hash := sha256.Sum256(w.Body.Bytes())
		require.False(t, seen[hash], leader.Name+" has a unique LPC appearance")
		seen[hash] = true
		image, err := png.Decode(w.Body)
		require.NoError(t, err)
		require.Equal(t, 640, image.Bounds().Dx())
		require.Equal(t, 256, image.Bounds().Dy())
	}
}

func TestEmbeddedCacheAndCompression(t *testing.T) {
	h, err := Handler()
	require.NoError(t, err)
	request := func(method, path, key, value string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		if key != "" {
			r.Header.Set(key, value)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	page := request(http.MethodGet, "/", "", "")
	version := regexp.MustCompile(`name="assets-version" content="([a-f0-9]+)"`).FindStringSubmatch(page.Body.String())
	require.Len(t, version, 2, "asset revision")
	png := request(http.MethodGet, "/assets/"+version[1]+"/terrain.png", "", "")
	require.Equal(t, http.StatusOK, png.Code)
	assert.Contains(t, png.Header().Get("Cache-Control"), "immutable")
	cached := request(http.MethodGet, "/assets/terrain.png", "If-None-Match", png.Header().Get("ETag"))
	assert.Equal(t, http.StatusNotModified, cached.Code)
	assert.Equal(t, "no-cache", cached.Header().Get("Cache-Control"), "unversioned artwork is revalidated")
	assert.Equal(t, http.StatusNotFound, request(http.MethodGet, "/assets/000000000000000000000000/terrain.png", "", "").Code,
		"another revision's artwork is never served")
	plain := request(http.MethodGet, "/game.wasm", "", "")
	require.Equal(t, http.StatusOK, plain.Code)
	require.True(t, bytes.HasPrefix(plain.Body.Bytes(), []byte("\x00asm")), "the uncompressed fallback is the binary itself")
	etags, sizes := map[string]bool{}, map[string]int{}
	for _, tt := range []struct{ header, want string }{
		{"gzip, deflate, br, zstd", "br"}, {"br;q=0, gzip", "gzip"}, {"gzip", "gzip"}, {"gzip; q=0", ""}, {"", ""},
	} {
		wasm := request(http.MethodGet, "/game.wasm", "Accept-Encoding", tt.header)
		assert.Equal(t, http.StatusOK, wasm.Code, "Accept-Encoding %q", tt.header)
		assert.Equal(t, tt.want, wasm.Header().Get("Content-Encoding"), "Accept-Encoding %q", tt.header)
		assert.Equal(t, "application/wasm", wasm.Header().Get("Content-Type"), "Accept-Encoding %q", tt.header)
		assert.Equal(t, "Accept-Encoding", wasm.Header().Get("Vary"), "Accept-Encoding %q", tt.header)
		etags[tt.want+" "+wasm.Header().Get("ETag")] = true
		sizes[tt.want] = wasm.Body.Len()
		// Make checks that the Brotli copy decompresses to the binary; Go has no Brotli decoder.
		if tt.want == "gzip" {
			unzipped, err := gzip.NewReader(wasm.Body)
			require.NoError(t, err)
			raw, err := io.ReadAll(unzipped)
			require.NoError(t, err)
			assert.Equal(t, plain.Body.Bytes(), raw, "the gzip copy is of the served binary")
		}
	}
	assert.Len(t, etags, 3, "each encoding has its own ETag")
	assert.Less(t, sizes["br"], sizes["gzip"])
	for _, name := range []string{"/game.wasm.br", "/game.wasm.gz"} {
		assert.Equal(t, http.StatusNotFound, request(http.MethodGet, name, "", "").Code, name)
	}
}

func TestPageLoadsFilesByContentHash(t *testing.T) {
	h, err := Handler()
	require.NoError(t, err)
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	page := get("/")
	assert.Equal(t, "no-cache", page.Header().Get("Cache-Control"), "the page is revalidated on every load")
	assert.NotContains(t, page.Body.String(), "?v=", "versions are in paths, which CDNs never ignore")
	ref := func(body, name, ext string) string {
		m := regexp.MustCompile(`"/` + regexp.QuoteMeta(name) + `\.([a-f0-9]{16})` + regexp.QuoteMeta(ext) + `"`).FindStringSubmatch(body)
		require.Len(t, m, 2, "%s%s is loaded by a versioned path", name, ext)
		return "/" + name + "." + m[1] + ext
	}
	var boot string
	for _, f := range [][2]string{{"style", ".css"}, {"wasm_exec", ".js"}, {"boot", ".js"}} {
		url := ref(page.Body.String(), f[0], f[1])
		w := get(url)
		require.Equal(t, http.StatusOK, w.Code, url)
		assert.Contains(t, w.Header().Get("Cache-Control"), "immutable", url)
		assert.Equal(t, get("/"+f[0]+f[1]).Header().Get("Content-Type"), w.Header().Get("Content-Type"), url)
		if f[0] == "boot" {
			boot = w.Body.String()
		}
	}
	wasm := ref(boot, "game", ".wasm")
	binary := get(wasm)
	require.Equal(t, http.StatusOK, binary.Code)
	assert.Contains(t, binary.Header().Get("Cache-Control"), "immutable")
	assert.Equal(t, "application/wasm", binary.Header().Get("Content-Type"))
	sum := sha256.Sum256(binary.Body.Bytes())
	assert.Equal(t, fmt.Sprintf("/game.%x.wasm", sum[:8]), wasm, "the version is the binary's own hash")
	assert.Equal(t, http.StatusNotFound, get("/game.0000000000000000.wasm").Code, "another build's binary is never served")
	for _, plain := range []string{"/game.wasm", "/boot.js"} {
		assert.Equal(t, "no-cache", get(plain).Header().Get("Cache-Control"), "%s isn't cached for good", plain)
	}
}

func TestLandingArtworkIsVersioned(t *testing.T) {
	h, err := Handler()
	require.NoError(t, err)
	urls, err := LandingURLs()
	require.NoError(t, err)
	for _, name := range []string{"coast.png", "sea.png", "lighthouse.png", "clouds.png", "icons.png", "discord.png", "github.png", "landing-trailer.png", "landing-battle.png", "og.png"} {
		url := urls[name]
		require.NotEmpty(t, url, name)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))
		require.Equal(t, http.StatusOK, w.Code, url)
		assert.Equal(t, "public, max-age=31536000, immutable", w.Header().Get("Cache-Control"), url)
		assert.Equal(t, "image/png", w.Header().Get("Content-Type"), url)
		sum := sha256.Sum256(w.Body.Bytes())
		assert.Equal(t, fmt.Sprintf("/landing/%s.%x.png", strings.TrimSuffix(name, ".png"), sum[:8]), url, "the version is the file's own hash")
		if name == "og.png" {
			preview, err := png.DecodeConfig(w.Body)
			require.NoError(t, err)
			assert.Equal(t, [2]int{1200, 630}, [2]int{preview.Width, preview.Height}, "the size login.html declares for link previews")
		}
	}
}

func TestLinkPreviewImageURLsLast(t *testing.T) {
	h, err := Handler()
	require.NoError(t, err)
	urls, err := LandingURLs()
	require.NoError(t, err)
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	current := get(urls["og.png"]).Body.Bytes()
	// og.32c45ccf6d945bdb.png is what lowtide.gg's pages published before the stable URL.
	for _, path := range []string{OGImage, "/landing/og.32c45ccf6d945bdb.png", "/landing/og.0000000000000000.png"} {
		if path == urls["og.png"] {
			continue // This build's image is that published one, served as a versioned file.
		}
		w := get(path)
		require.Equal(t, http.StatusOK, w.Code, path)
		assert.Equal(t, "image/png", w.Header().Get("Content-Type"), path)
		assert.Equal(t, "public, max-age=3600", w.Header().Get("Cache-Control"), "%s follows the current image", path)
		assert.Equal(t, current, w.Body.Bytes(), path)
	}
	assert.Equal(t, http.StatusNotFound, get("/landing/coast.0000000000000000.png").Code, "only the preview image answers old versions")
	assert.Equal(t, http.StatusNotFound, get("/og/other.png").Code)
}

func TestPageNamesItsClientBuild(t *testing.T) {
	h, err := Handler()
	require.NoError(t, err)
	build, err := ClientBuild()
	require.NoError(t, err)
	require.Regexp(t, `^[0-9a-f]{16}$`, build)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	assert.Contains(t, w.Body.String(), `<meta name="client-build" content="`+build+`">`)
}

func TestLandingTrailerStreams(t *testing.T) {
	h, err := Handler()
	require.NoError(t, err)
	urls, err := LandingURLs()
	require.NoError(t, err)
	url := urls["landing-trailer.mp4"]
	require.NotEmpty(t, url)
	r := httptest.NewRequest(http.MethodGet, url, nil)
	r.Header.Set("Accept-Encoding", "gzip, br")
	r.Header.Set("Range", "bytes=0-1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	// Safari plays video only from servers that answer byte ranges.
	require.Equal(t, http.StatusPartialContent, w.Code)
	assert.Equal(t, "video/mp4", w.Header().Get("Content-Type"))
	assert.Empty(t, w.Header().Get("Content-Encoding"))
	assert.Equal(t, "public, max-age=31536000, immutable", w.Header().Get("Cache-Control"))
	assert.Equal(t, 2, w.Body.Len())
	assert.Regexp(t, `^bytes 0-1/\d+$`, w.Header().Get("Content-Range"))
}

func TestPersonSheetsBreatheInPlace(t *testing.T) {
	h, err := Handler()
	require.NoError(t, err)
	for look := 0; ; look++ {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/assets/person-%d.png", look), nil))
		if w.Code == http.StatusNotFound {
			require.Greater(t, look, 40)
			return
		}
		sheet, err := png.Decode(w.Body)
		require.NoError(t, err)
		for row := range 4 {
			stand, breath := frameAlpha(sheet, 0, row), frameAlpha(sheet, scenery.PersonBreath, row)
			require.NotEqual(t, stand, breath, "person-%d row %d breathes", look, row)
			bottom := 63
			for stand[bottom] == "" {
				bottom--
			}
			for y := bottom - 2; y <= 63; y++ {
				require.Equal(t, stand[y], breath[y], "person-%d row %d keeps its feet planted", look, row)
			}
		}
	}
}

// frameAlpha lists the opaque pixels of each line of a 64px character frame.
func frameAlpha(sheet image.Image, col, row int) [64]string {
	var lines [64]string
	for y := range 64 {
		for x := range 64 {
			if r, g, b, a := sheet.At(col*64+x, row*64+y).RGBA(); a > 0 {
				lines[y] += fmt.Sprintf("%d:%x%x%x%x,", x, r, g, b, a)
			}
		}
	}
	return lines
}

// art decodes embedded sheets once and reports whether a world pixel of a sprite is opaque.
type art map[string]image.Image

func (a art) opaque(t *testing.T, sp scenery.Sprite, wx, wy int) bool {
	x, y := wx-sp.X+sp.Src.Min.X, wy-sp.Y+sp.Src.Min.Y
	if !(image.Point{x, y}).In(sp.Src) {
		return false
	}
	im, ok := a[sp.Sheet]
	if !ok {
		raw, err := dist.ReadFile("dist/assets/" + sp.Sheet)
		require.NoError(t, err)
		im, err = png.Decode(bytes.NewReader(raw))
		require.NoError(t, err)
		a[sp.Sheet] = im
	}
	_, _, _, alpha := im.At(x, y).RGBA()
	return alpha > 0x8000
}

// body lists the opaque pixels of a standing rider on tile (0, 0).
func (a art) body(t *testing.T) []image.Point {
	sp := scenery.Person(0, 0, 0, 0, 0)
	var out []image.Point
	for y := sp.Y; y < sp.Y+sp.Src.Dy(); y++ {
		for x := sp.X; x < sp.X+sp.Src.Dx(); x++ {
			if a.opaque(t, sp, x, y) {
				out = append(out, image.Pt(x, y))
			}
		}
	}
	require.NotEmpty(t, out)
	return out
}

func hiddenShare(t *testing.T, a art, body []image.Point, objects []scenery.Sprite, dx, dy int) int {
	hid := 0
	for _, p := range body {
		for _, sp := range objects {
			if a.opaque(t, sp, p.X+dx, p.Y+dy) {
				hid++
				break
			}
		}
	}
	return hid * 100 / len(body)
}

// TestNoWalkableTileIsInsideScenery renders every map's scenery over a rider on each walkable
// tile. No single object sorted on the rider's own row may overlap most of it, which would look
// like walking through solid scenery. Art from rows further down (canopies, roofs, trunks in
// front) may hide the rider: that is depth sorting at work. Tall grass deliberately hides the
// legs of a rider standing in it, and stepping onto an exit such as a door moves the rider on
// at once.
func TestNoWalkableTileIsInsideScenery(t *testing.T) {
	a := art{}
	body := a.body(t)
	bounds := image.Rectangle{}
	for _, p := range body {
		bounds = bounds.Union(image.Rectangle{p, p.Add(image.Pt(1, 1))})
	}
	for id, m := range game.World {
		objects := scenery.Build(id, m).Objects
		for y := range m.H {
			for x := range m.W {
				if !m.Passable(x, y) || slices.ContainsFunc(m.Exits, func(e game.Exit) bool { return e.X == x && e.Y == y }) {
					continue
				}
				dx, dy, depth := x*scenery.Tile, y*scenery.Tile, (y+1)*scenery.Tile
				for _, sp := range objects {
					near := image.Rect(sp.X, sp.Y, sp.X+sp.Src.Dx(), sp.Y+sp.Src.Dy()).Overlaps(bounds.Add(image.Pt(dx, dy)))
					if near && sp.Depth == depth && !scenery.Rustles(sp) {
						assert.Less(t, hiddenShare(t, a, body, []scenery.Sprite{sp}, dx, dy), game.Hidden,
							"%s: a rider at %d,%d stands inside solid scenery", m.Name, x, y)
					}
				}
			}
		}
	}
}

// TestGroundCoversEveryTile checks that every tile of every map has opaque ground or water
// art under its centre and corners, so no tile shows through to the black background.
func TestGroundCoversEveryTile(t *testing.T) {
	a := art{}
	const tile = scenery.Tile
	for id, m := range game.World {
		scene := scenery.Build(id, m)
		under := map[image.Point][]scenery.Sprite{}
		for _, sp := range append(slices.Clone(scene.Ground), scene.Water...) {
			for ty := sp.Y / tile; ty <= (sp.Y+sp.Src.Dy()-1)/tile; ty++ {
				for tx := sp.X / tile; tx <= (sp.X+sp.Src.Dx()-1)/tile; tx++ {
					under[image.Pt(tx, ty)] = append(under[image.Pt(tx, ty)], sp)
				}
			}
		}
		for y := range m.H {
			for x := range m.W {
				for _, p := range []image.Point{{16, 16}, {3, 3}, {28, 3}, {3, 28}, {28, 28}} {
					wx, wy := x*tile+p.X, y*tile+p.Y
					assert.True(t, slices.ContainsFunc(under[image.Pt(x, y)], func(sp scenery.Sprite) bool { return a.opaque(t, sp, wx, wy) }),
						"%s: nothing is drawn under tile %d,%d", m.Name, x, y)
				}
			}
		}
	}
}

// TestPropFootprintsMatchArtwork keeps game's collision metadata in step with props.png.
func TestPropFootprintsMatchArtwork(t *testing.T) {
	a := art{}
	body := a.body(t)
	for i, shades := range game.Footprints {
		if i == scenery.TallGrass || i == scenery.TallGrass2 {
			continue
		}
		var want []game.Shade
		for dy := 0; dy >= -5; dy-- {
			for dx := -2; dx <= 2; dx++ {
				pct := 0
				for _, jitter := range []int{-4, 0, 4} {
					sp := scenery.Sprite{Sheet: scenery.PropSheet, Src: image.Rect(i%8*128, i/8*176, i%8*128+128, i/8*176+176),
						X: scenery.Tile/2 + jitter - 64, Y: scenery.Tile - 4 - 176 + 8}
					pct = max(pct, hiddenShare(t, a, body, []scenery.Sprite{sp}, dx*scenery.Tile, dy*scenery.Tile))
				}
				if (dx != 0 || dy != 0) && pct >= 10 {
					want = append(want, game.Shade{DX: dx, DY: dy, Pct: pct})
				}
			}
		}
		assert.Equal(t, want, shades, "prop %d", i)
	}
}
