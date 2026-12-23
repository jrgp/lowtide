package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPageIsThePlayerGuideAndCatalog(t *testing.T) {
	readme := "# Lowtide\n\nIntro.\n\n## The coast\n\nSee [the catalog](MONSTERS.md).\n\n" +
		"## How to play\n\n| | Keys |\n|---|---|\n| Walk | WASD |\n\nThe public server is here. See [Self-hosting](#self-hosting).\n\n" +
		"## Self-hosting\n\nRun a container.\n"
	catalog := notice + "# Lowtide monsters\n\nEvery monster.\nBack to the [README](README.md). Play.\n\n## Species\n\n" +
		`<img src="assets/monsters/beast-0.png" alt="Smog">` + "\n"
	out, err := page(readme, catalog)
	require.NoError(t, err)
	html := string(out)
	assert.Less(t, strings.Index(html, `id="how-to-play"`), strings.Index(html, `id="the-coast"`), "the controls come first")
	assert.Contains(t, html, "<td>WASD</td>")
	assert.Contains(t, html, `href="#monsters"`)
	assert.Contains(t, html, `<h3 id="species">`)
	assert.Contains(t, html, `<img loading="lazy" src="/assets/beast-0.png" alt="Smog">`)
	for _, gone := range []string{"Intro.", "Self-hosting", "The public server", "Run a container", "README.md", "DO NOT EDIT"} {
		assert.NotContains(t, html, gone)
	}
}
