package game

import (
	"image/color"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEveryElementHasADistinctEmblemInItsColor(t *testing.T) {
	shapes := map[string]string{}
	for e, name := range Elements {
		shape := ""
		for _, row := range Emblems[e] {
			require.Len(t, row, EmblemSize, name)
			for _, px := range row {
				require.Contains(t, ".#-+o", string(px), name)
				if px == '.' {
					shape += "."
				} else {
					shape += "x"
				}
			}
		}
		require.NotContains(t, shapes, shape, "%s has the same silhouette as %s", name, shapes[shape])
		shapes[shape] = name

		img := EmblemImage(Element(e), 2)
		require.Equal(t, 2*(EmblemSize+2), img.Bounds().Dx())
		found := false
		for y := range img.Bounds().Dy() {
			for x := range img.Bounds().Dx() {
				found = found || img.NRGBAAt(x, y) == color.NRGBA(ElementColors[e])
			}
		}
		assert.True(t, found, "%s emblem uses its element color", name)
	}
}
