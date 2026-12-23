package main

import (
	"bytes"
	"fmt"
	"html/template"
	"os"
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
)

// The player guide served at /docs: README's sections about playing, from "The coast" up to
// "Self-hosting", followed by the monster catalog. The controls come first.
const (
	guideFrom  = "## The coast\n"
	guideUntil = "## Self-hosting\n"
	controls   = "## How to play\n"
)

var heading = regexp.MustCompile(`(?m)^(#+) `)

// page renders the player guide from README.md and the generated monster catalog.
func page(readme, catalog string) ([]byte, error) {
	from, until := strings.Index(readme, guideFrom), strings.Index(readme, guideUntil)
	if from < 0 || until < from {
		return nil, fmt.Errorf("README.md needs %q before %q", strings.TrimSpace(guideFrom), strings.TrimSpace(guideUntil))
	}
	guide := readme[from:until]
	at := strings.Index(guide, controls)
	if at < 0 {
		return nil, fmt.Errorf("README.md has no %q section", strings.TrimSpace(controls))
	}
	// Move the controls to the front, and leave out the pointer to self-hosting at their end.
	howTo, _, _ := strings.Cut(guide[at:], "\nThe public server is ")
	guide = howTo + "\n" + guide[:at]
	guide = strings.ReplaceAll(guide, "](MONSTERS.md)", "](#monsters)")

	// The catalog loses its generated notice, title and README link, and its headings sit
	// below the page's Monsters heading.
	_, catalog, _ = strings.Cut(catalog, "# Lowtide monsters\n")
	_, catalog, _ = strings.Cut(catalog, "Back to the [README]")
	_, catalog, _ = strings.Cut(catalog, "\n")
	catalog = heading.ReplaceAllString(catalog, "#$1 ")
	catalog = strings.ReplaceAll(catalog, `<img src="`+spriteDir+`/`, `<img loading="lazy" src="/assets/`)

	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
		// The sources are committed documentation, which uses inline HTML for sprites.
		goldmark.WithRendererOptions(html.WithUnsafe()),
	)
	var guideHTML, catalogHTML bytes.Buffer
	if err := md.Convert([]byte(guide), &guideHTML); err != nil {
		return nil, err
	}
	if err := md.Convert([]byte(catalog), &catalogHTML); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	err := pageTemplate.Execute(&b, map[string]template.HTML{
		"Guide": template.HTML(guideHTML.String()), "Catalog": template.HTML(catalogHTML.String()),
	})
	return b.Bytes(), err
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
nav{background:#1a2c38;border:1px solid #33505f;border-radius:6px;padding:10px 14px;margin:14px 0;font-size:14px}
.play{display:inline-block;margin:6px 0 4px;padding:8px 16px;border-radius:6px;background:#f5bc79;color:#101d26;font-weight:700;text-decoration:none}
table{display:block;overflow-x:auto;border-collapse:collapse;margin:12px 0;font-size:13px}
th,td{border:1px solid #33505f;padding:5px 8px;vertical-align:middle}
th{background:#1a2c38;color:#f5bc79;text-align:left} tr:nth-child(even) td{background:#14242e}
td img{display:block;margin:auto;image-rendering:pixelated}
.meta{color:#b5c6c8;font-size:13px}
</style></head><body><main>
<h1>How to play Lowtide</h1>
<p>Lowtide is a multiplayer monster-collecting RPG for phone and desktop browsers. Sign in
with Discord to start, and your progress is saved as you play.</p>
<a class="play" href="/">Play Lowtide</a>
<nav>Jump to: <a href="#how-to-play">Controls</a> · <a href="#the-coast">The coast</a> ·
<a href="#monsters-and-battles">Battles</a> · <a href="#other-riders">Other riders</a> ·
<a href="#monsters">Monsters</a> · <a href="#learnsets">Learnsets</a></nav>
{{.Guide}}
<h2 id="monsters">Monsters</h2>
{{.Catalog}}
<p class="meta"><a href="/">Back to Lowtide</a> · <a href="/credits">Artwork credits</a></p>
</main></body></html>
`))

// writePage writes the player guide to path. It is build output, not committed.
func writePage(path string, catalog []byte) error {
	readme, err := os.ReadFile("README.md")
	if err != nil {
		return err
	}
	out, err := page(string(readme), string(catalog))
	if err != nil {
		return err
	}
	return os.WriteFile(path, out, 0o644)
}
