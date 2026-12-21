package web

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestEmbeddedCacheAndCompression(t *testing.T) {
	h, err := Handler()
	if err != nil {
		t.Fatal(err)
	}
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
	if len(version) != 2 {
		t.Fatal("missing asset revision")
	}
	png := request(http.MethodGet, "/assets/tiles.png?v="+version[1], "", "")
	if png.Code != 200 || !strings.Contains(png.Header().Get("Cache-Control"), "immutable") {
		t.Fatal("versioned asset isn't immutable")
	}
	cached := request(http.MethodGet, "/assets/tiles.png", "If-None-Match", png.Header().Get("ETag"))
	if cached.Code != 304 {
		t.Fatalf("expected ETag revalidation, got %d", cached.Code)
	}
	for _, tt := range []struct{ header, want string }{{"br, gzip", "gzip"}, {"gzip; q=0", ""}} {
		wasm := request(http.MethodHead, "/game.wasm", "Accept-Encoding", tt.header)
		if wasm.Code != 200 || wasm.Header().Get("Content-Encoding") != tt.want || wasm.Header().Get("Content-Type") != "application/wasm" {
			t.Fatalf("Accept-Encoding %q: %d %v", tt.header, wasm.Code, wasm.Header())
		}
	}
}
