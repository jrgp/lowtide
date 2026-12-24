package main

import (
	"bytes"
	"image"
	"image/png"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPageIsThePlayerGuideAndCatalog(t *testing.T) {
	const figure = `[![A rider in town](screenshots/guide-town.png)](screenshots/guide-town.png)`
	guide := "## Get moving\n\n| | Keys |\n|---|---|\n| Walk | WASD |\n\n" + figure +
		"\n\nSee the [catalog](../MONSTERS.md) and [type chart](../MONSTERS.md#type-effectiveness).\n" +
		`<img src="../assets/emblems/ice.png" alt=""> Ice` + "\n\n" +
		"Read the [source](https://github.com/jrgp/lowtide) or https://example.com/art.\n"
	catalog := notice + "# Lowtide monsters\n\nBack to the README.\n\n## Type effectiveness\n\n## Species\n\n" +
		`<img src="assets/monsters/beast-0.png" alt="Smog"> <img src="assets/emblems/fire.png" alt=""> Fire` + "\n\n## Learnsets\n"
	var pic bytes.Buffer
	require.NoError(t, png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 30, 40))))
	source := fstest.MapFS{
		"docs/screenshots/guide-town.png":   {Data: pic.Bytes()},
		"docs/screenshots/guide-unused.png": {Data: pic.Bytes()},
	}
	out, images, err := page([]byte(guide), catalog, source)
	require.NoError(t, err)
	assert.Equal(t, files{"guide-images/guide-town.png": pic.Bytes()}, images)
	html := string(out)
	for _, s := range []string{
		`href="#get-moving">Get moving`, `id="get-moving"`, `<td>WASD</td>`,
		`href="#monsters">catalog`, `href="#type-effectiveness">type chart`, `id="type-effectiveness"`,
		`href="#learnsets">Learnsets`, `<h3 id="learnsets">`,
		`href="/guide-images/guide-town.png" class="guide-image"`,
		`src="/guide-images/guide-town.png" alt="A rider in town" loading="lazy" decoding="async" width="30" height="40"`,
		`<img loading="lazy" decoding="async" src="/assets/beast-0.png" alt="Smog">`,
		// Type emblems from the guide in docs/ and the catalog at the root are both served.
		`<img class="emblem" src="/assets/emblem-ice.png" alt=""> Ice`, `<img class="emblem" src="/assets/emblem-fire.png" alt=""> Fire`,
		// Other sites open in a new tab; the guide's own links don't.
		`<a href="https://github.com/jrgp/lowtide" target="_blank" rel="noopener">source</a>`,
		`<a href="https://example.com/art" target="_blank" rel="noopener">https://example.com/art</a>`,
	} {
		assert.Contains(t, html, s)
	}
	for _, gone := range []string{"Back to the README", "DO NOT EDIT", "guide-unused.png", "../MONSTERS.md", `#monsters" target`} {
		assert.NotContains(t, html, gone)
	}
}

func TestPageRejectsBrokenGuideScreenshots(t *testing.T) {
	source := fstest.MapFS{"docs/screenshots/guide-broken.png": {Data: []byte("not a PNG")}}
	for _, tt := range []struct{ figure, errorText string }{
		{`![Town](screenshots/guide-town.png)`, "must have alt text and link to itself"},
		{`[![](screenshots/guide-town.png)](screenshots/guide-town.png)`, "must have alt text and link to itself"},
		{`[![Town](screenshots/guide-town.png)](screenshots/guide-town.png)`, "file does not exist"},
		{`[![Town](screenshots/guide-broken.png)](screenshots/guide-broken.png)`, "guide-broken.png"},
	} {
		t.Run(tt.figure, func(t *testing.T) {
			_, _, err := page([]byte(tt.figure), "", source)
			require.ErrorContains(t, err, tt.errorText)
		})
	}
}
