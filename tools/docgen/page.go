package main

import (
	"bytes"
	"fmt"
	"html/template"
	"image/png"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
)

const (
	guideSource = "docs/how-to-play.md"
	guideImages = "guide-images"
)

var heading = regexp.MustCompile(`(?m)^(#+) `)
var screenshot = regexp.MustCompile(`^screenshots/guide-[a-z-]+\.png$`)

type section struct{ ID, Title string }

// page renders the guide and catalog, returning only the screenshots the guide uses.
func page(guide []byte, catalog string, source fs.FS) ([]byte, files, error) {
	// The catalog loses its generated notice, title and README link, and its headings sit
	// below the page's Monsters heading.
	_, catalog, _ = strings.Cut(catalog, "\n## Type effectiveness\n")
	catalog = "## Type effectiveness\n" + catalog
	catalog = heading.ReplaceAllString(catalog, "#$1 ")
	catalog = strings.ReplaceAll(catalog, `<img src="`+spriteDir+`/`, `<img loading="lazy" decoding="async" src="/assets/`)
	catalog = servedEmblems(catalog)

	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
		// The committed guide and generated catalog use HTML for anchors and sprites.
		goldmark.WithRendererOptions(html.WithUnsafe()),
	)
	body := md.Parser().Parse(text.NewReader(guide))
	var sections []section
	images := files{}
	err := ast.Walk(body, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := node.(type) {
		case *ast.Heading:
			if n.Level == 2 {
				id, _ := n.AttributeString("id")
				sections = append(sections, section{string(id.([]byte)), string(n.Text(guide))})
			}
		case *ast.Link:
			if suffix, found := strings.CutPrefix(string(n.Destination), "../MONSTERS.md"); found {
				if suffix == "" {
					suffix = "#monsters"
				}
				n.Destination = []byte(suffix)
			}
			newTab(n, n.Destination)
		case *ast.AutoLink:
			newTab(n, n.URL(guide))
		case *ast.Image:
			name := string(n.Destination)
			link, linked := n.Parent().(*ast.Link)
			if !screenshot.MatchString(name) || !linked || !bytes.Equal(link.Destination, n.Destination) ||
				len(bytes.TrimSpace(n.Text(guide))) == 0 {
				return ast.WalkStop, fmt.Errorf("%s: screenshot %q must have alt text and link to itself as screenshots/guide-*.png", guideSource, name)
			}
			file := path.Join("docs", name)
			raw, err := fs.ReadFile(source, file)
			if err != nil {
				return ast.WalkStop, err
			}
			img, err := png.DecodeConfig(bytes.NewReader(raw))
			if err != nil {
				return ast.WalkStop, fmt.Errorf("%s: %w", file, err)
			}
			dist := path.Join(guideImages, path.Base(name))
			images[dist] = raw
			n.Destination = []byte("/" + dist)
			link.Destination = n.Destination
			link.SetAttributeString("class", "guide-image")
			n.SetAttributeString("loading", "lazy")
			n.SetAttributeString("decoding", "async")
			n.SetAttributeString("width", strconv.Itoa(img.Width))
			n.SetAttributeString("height", strconv.Itoa(img.Height))
		}
		return ast.WalkContinue, nil
	})
	if err != nil {
		return nil, nil, err
	}
	sections = append(sections, section{"monsters", "Monster catalog"}, section{"learnsets", "Learnsets"})

	var guideHTML, catalogHTML bytes.Buffer
	if err := md.Renderer().Render(&guideHTML, guide, body); err != nil {
		return nil, nil, err
	}
	if err := md.Convert([]byte(catalog), &catalogHTML); err != nil {
		return nil, nil, err
	}
	var b bytes.Buffer
	err = pageTemplate.Execute(&b, struct {
		Sections       []section
		Guide, Catalog template.HTML
	}{
		sections, template.HTML(servedEmblems(guideHTML.String())), template.HTML(catalogHTML.String()),
	})
	return b.Bytes(), images, err
}

// servedEmblems points the type emblems at the copies tools/assetgen serves under /assets,
// whether linked from the repository root or from docs/.
func servedEmblems(s string) string {
	for _, prefix := range []string{"", "../"} {
		s = strings.ReplaceAll(s, `src="`+prefix+emblemDir+`/`, `class="emblem" src="/assets/emblem-`)
	}
	return s
}

// newTab makes a link to another site open in a new tab, so a player who opened the guide
// from the game keeps the game open.
func newTab(n ast.Node, destination []byte) {
	if bytes.HasPrefix(destination, []byte("https://")) || bytes.HasPrefix(destination, []byte("http://")) {
		n.SetAttributeString("target", "_blank")
		n.SetAttributeString("rel", "noopener")
	}
}

// pageTemplate follows the artwork credits page's look (tools/assetgen/credits.py).
var pageTemplate = template.Must(template.New("docs").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Lowtide · How to play</title>
<link rel="icon" href="/favicon.ico" sizes="any"><link rel="icon" href="/icon-192.png" type="image/png" sizes="192x192"><link rel="apple-touch-icon" href="/apple-touch-icon.png">
<style>
body{margin:0;background:#101d26;color:#f7ead2;font:15px/1.5 system-ui,sans-serif}
main{max-width:760px;margin:auto;padding:24px 18px 48px}
h1{color:#f5bc79;font-size:26px;margin:0 0 8px} h2{color:#f5bc79;margin-top:32px} h3{color:#f5bc79;margin:24px 0 4px;font-size:17px}
a{color:#8fd3c7} strong{color:#ffecd0} code{font-size:13px;color:#d6c7a6}
nav{background:#1a2c38;border:1px solid #33505f;border-radius:6px;padding:10px 14px;margin:14px 0}
nav ul{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,13rem),1fr));gap:4px 16px;list-style:none;padding:0;margin:6px 0 0}
nav a{display:block;padding:4px 0}
.play{display:inline-block;margin:6px 0 4px;padding:8px 16px;border-radius:6px;background:#f5bc79;color:#101d26;font-weight:700;text-decoration:none}
.guide-image{display:block;width:fit-content;max-width:100%;margin:auto}
.guide-image img{display:block;width:auto;height:auto;max-width:100%;max-height:70vh;border-radius:6px}
table{display:block;overflow-x:auto;border-collapse:collapse;margin:12px 0;font-size:13px}
th,td{border:1px solid #33505f;padding:5px 8px;vertical-align:middle}
th{background:#1a2c38;color:#f5bc79;text-align:left} tr:nth-child(even) td{background:#14242e}
td img{display:block;margin:auto;image-rendering:pixelated}
img.emblem{display:inline-block;vertical-align:middle;margin:0 2px 2px 0;image-rendering:pixelated}
.meta{color:#b5c6c8;font-size:13px}
</style></head><body><main>
<h1>How to play Lowtide</h1>
<p>A quick guide to exploring the coast, building your team, and playing with friends.
Select any screenshot to view it at full resolution.</p>
<a class="play" href="/">Play Lowtide</a>
<nav id="contents" aria-labelledby="contents-label"><strong id="contents-label">On this page</strong>
<ul>{{range .Sections}}<li><a href="#{{.ID}}">{{.Title}}</a></li>{{end}}</ul></nav>
{{.Guide}}
<p class="meta"><a href="#contents">Back to contents</a></p>
<h2 id="monsters">Monster catalog</h2>
{{.Catalog}}
<p class="meta"><a href="#contents">Back to contents</a> · <a href="/">Back to Lowtide</a> · <a href="/credits">Artwork credits</a></p>
</main></body></html>
`))

// writePage writes the player guide to path. It is build output, not committed.
func writePage(output string, catalog []byte) error {
	guide, err := os.ReadFile(guideSource)
	if err != nil {
		return err
	}
	// The template places the title before the contents menu.
	guide, ok := bytes.CutPrefix(guide, []byte("# How to play Lowtide\n"))
	if !ok {
		return fmt.Errorf("%s: missing title", guideSource)
	}
	out, images, err := page(guide, string(catalog), os.DirFS("."))
	if err != nil {
		return err
	}
	dist := filepath.Dir(output)
	dir := filepath.Join(dist, guideImages)
	// A screenshot removed from the guide must also disappear from the embedded output.
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for name, data := range images {
		if err := os.WriteFile(filepath.Join(dist, filepath.FromSlash(name)), data, 0o644); err != nil {
			return err
		}
	}
	return os.WriteFile(output, out, 0o644)
}
