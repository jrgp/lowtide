package web

import (
	"crypto/sha256"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"lowtide/internal/game"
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
		require.Equal(t, 576, image.Bounds().Dx())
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
		require.Equal(t, 576, image.Bounds().Dx())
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
	png := request(http.MethodGet, "/assets/terrain.png?v="+version[1], "", "")
	require.Equal(t, http.StatusOK, png.Code)
	assert.Contains(t, png.Header().Get("Cache-Control"), "immutable")
	cached := request(http.MethodGet, "/assets/terrain.png", "If-None-Match", png.Header().Get("ETag"))
	assert.Equal(t, http.StatusNotModified, cached.Code)
	for _, tt := range []struct{ header, want string }{{"br, gzip", "gzip"}, {"gzip; q=0", ""}} {
		wasm := request(http.MethodHead, "/game.wasm", "Accept-Encoding", tt.header)
		assert.Equal(t, http.StatusOK, wasm.Code, "Accept-Encoding %q", tt.header)
		assert.Equal(t, tt.want, wasm.Header().Get("Content-Encoding"), "Accept-Encoding %q", tt.header)
		assert.Equal(t, "application/wasm", wasm.Header().Get("Content-Type"), "Accept-Encoding %q", tt.header)
	}
}
