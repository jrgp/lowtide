package web

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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
