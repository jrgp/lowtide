package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"regexp"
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
		files[strings.TrimPrefix(name, "dist/")] = file{raw, etag(raw)}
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
	// Long-cached URLs carry their version in the path, never in a query string, so a CDN
	// that ignores query strings still can't serve an old build under a new URL. The page
	// loads its script, stylesheet and game binary as name.<content hash>.ext, and the
	// client loads artwork from /assets/<revision>/. boot.js names game.wasm, so it is
	// versioned first.
	hashed := map[string]string{}
	for name, f := range files {
		if strings.HasPrefix(name, "landing/") {
			hashed[hashedName(name, f.data)] = name
		}
	}
	versioned := func(into, name string) error {
		alias := hashedName(name, files[name].data)
		hashed[alias] = name
		quoted := []byte(`"/` + name + `"`)
		data := files[into].data
		if !bytes.Contains(data, quoted) {
			return fmt.Errorf("%s doesn't load %s", into, quoted)
		}
		data = bytes.ReplaceAll(data, quoted, []byte(`"/`+alias+`"`))
		files[into] = file{data, etag(data)}
		return nil
	}
	index := bytes.ReplaceAll(files["index.html"].data, []byte("ASSETS_REVISION"), []byte(revision))
	if !bytes.Contains(index, []byte("CLIENT_BUILD")) {
		return nil, fmt.Errorf("index.html doesn't name its client build")
	}
	index = bytes.ReplaceAll(index, []byte("CLIENT_BUILD"), []byte(buildID(files["game.wasm"].data)))
	files["index.html"] = file{index, etag(index)}
	for _, ref := range [][2]string{{"boot.js", "game.wasm"}, {"index.html", "style.css"}, {"index.html", "wasm_exec.js"}, {"index.html", "boot.js"}, {"index.html", "sound.js"}} {
		if err := versioned(ref[0], ref[1]); err != nil {
			return nil, err
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" {
			name = "index.html"
		}
		// A versioned URL names exactly one file's content. Any other version is a 404, so no
		// cache ever stores today's file under yesterday's URL.
		forever, preview := false, false
		if base, ok := hashed[name]; ok {
			name, forever = base, true
		} else if name == OGImage[1:] || legacyOG.MatchString(name) {
			// Link previews keep the image URL they were published with, so the social
			// preview has a stable URL, and every earlier versioned one still answers.
			name, preview = "landing/og.png", true
		} else if rest, ok := strings.CutPrefix(name, "assets/"+revision+"/"); ok {
			name, forever = "assets/"+rest, true
		}
		key := name
		if name == "game.wasm" {
			w.Header().Set("Content-Type", "application/wasm")
			w.Header().Set("Vary", "Accept-Encoding")
			// Both encodings are compressed at build time from the same binary.
			for _, coding := range [][2]string{{"br", ".br"}, {"gzip", ".gz"}} {
				if accepts(r.Header.Get("Accept-Encoding"), coding[0]) {
					key += coding[1]
					w.Header().Set("Content-Encoding", coding[0])
					break
				}
			}
		}
		if path.Ext(name) == ".mp4" {
			// Go's built-in MIME table lacks MP4, and a minimal container has no system one.
			w.Header().Set("Content-Type", "video/mp4")
		}
		f, ok := files[key]
		if !ok || strings.HasSuffix(name, ".gz") || strings.HasSuffix(name, ".br") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("ETag", f.etag)
		w.Header().Set("Cache-Control", "no-cache")
		if forever {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else if preview {
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}

		http.ServeContent(w, r, path.Base(name), time.Time{}, bytes.NewReader(f.data))
	}), nil
}

// LandingURLs maps each file of the sign-in page's artwork and screenshots, by base name,
// to the versioned URL that Handler serves it from with a long cache lifetime.
func LandingURLs() (map[string]string, error) {
	entries, err := dist.ReadDir("dist/landing")
	if err != nil {
		return nil, err
	}
	urls := make(map[string]string)
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		name := "landing/" + entry.Name()
		data, err := dist.ReadFile("dist/" + name)
		if err != nil {
			return nil, err
		}
		urls[entry.Name()] = "/" + hashedName(name, data)
	}
	return urls, nil
}

// OGImage is the social preview image's permanent URL.
const OGImage = "/og/lowtide.png"

// legacyOG matches the versioned preview URLs that earlier releases published.
var legacyOG = regexp.MustCompile(`^landing/og\.[0-9a-f]{16}\.png$`)

// ClientBuild identifies the game client embedded in this server: the content hash of
// game.wasm, which index.html also names, so a page knows which build it is running.
func ClientBuild() (string, error) {
	data, err := dist.ReadFile("dist/game.wasm")
	if err != nil {
		return "", err
	}
	return buildID(data), nil
}

func buildID(data []byte) string {
	sum := sha256.Sum256(data)
	return fmt.Sprintf("%x", sum[:8])
}

// hashedName is name.<content hash>.ext, a URL whose content never changes.
func hashedName(name string, data []byte) string {
	sum := sha256.Sum256(data)
	ext := path.Ext(name)
	return fmt.Sprintf("%s.%x%s", strings.TrimSuffix(name, ext), sum[:8], ext)
}

func etag(data []byte) string {
	sum := sha256.Sum256(data)
	return fmt.Sprintf(`"%x"`, sum[:12])
}

func accepts(header, coding string) bool {
	for _, term := range strings.Split(header, ",") {
		name, opts, _ := strings.Cut(strings.TrimSpace(term), ";")
		if !strings.EqualFold(strings.TrimSpace(name), coding) {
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
