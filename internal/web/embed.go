package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
)

//go:embed all:dist
var dist embed.FS

type file struct {
	data []byte
	etag string
}

func Handler() (http.Handler, error) {
	files := make(map[string]file)
	h := sha256.New()
	err := fs.WalkDir(dist, "dist", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if strings.HasPrefix(entry.Name(), ".") {
			return nil
		}
		raw, err := dist.ReadFile(name)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(raw)
		files[strings.TrimPrefix(name, "dist/")] = file{raw, fmt.Sprintf(`"%x"`, sum[:12])}
		if strings.HasPrefix(name, "dist/assets/") {
			h.Write([]byte(name))
			h.Write(sum[:])
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	revision := fmt.Sprintf("%x", h.Sum(nil)[:12])
	index := bytes.ReplaceAll(files["index.html"].data, []byte("ASSETS_REVISION"), []byte(revision))
	sum := sha256.Sum256(index)
	files["index.html"] = file{index, fmt.Sprintf(`"%x"`, sum[:12])}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" {
			name = "index.html"
		}
		key := name
		if name == "game.wasm" {
			w.Header().Set("Content-Type", "application/wasm")
			w.Header().Set("Vary", "Accept-Encoding")
			if acceptsGzip(r.Header.Get("Accept-Encoding")) {
				key += ".gz"
				w.Header().Set("Content-Encoding", "gzip")
			}
		}
		f, ok := files[key]
		if !ok || strings.HasSuffix(name, ".gz") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("ETag", f.etag)
		w.Header().Set("Cache-Control", "no-cache")
		if strings.HasPrefix(name, "assets/") && r.URL.Query().Get("v") == revision {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}

		http.ServeContent(w, r, path.Base(name), time.Time{}, bytes.NewReader(f.data))
	}), nil
}

func acceptsGzip(header string) bool {
	for _, term := range strings.Split(header, ",") {
		name, opts, _ := strings.Cut(strings.TrimSpace(term), ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		if opts == "" {
			return true
		}
		value, ok := strings.CutPrefix(strings.TrimSpace(opts), "q=")
		weight, err := strconv.ParseFloat(value, 64)
		return ok && err == nil && weight > 0 && weight <= 1
	}
	return false
}
