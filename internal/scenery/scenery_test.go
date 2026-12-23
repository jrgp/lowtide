package scenery

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"lowtide/internal/game"
)

// The Python asset pipeline and this package index the same sheets.
func TestIndicesMatchAssetPipeline(t *testing.T) {
	raw, err := os.ReadFile("../../tools/assetgen/lpc.py")
	require.NoError(t, err)
	src := string(raw)
	block := func(name string) string {
		m := regexp.MustCompile(`(?s)\n` + name + ` = \[(.*?)\n\]`).FindStringSubmatch(src)
		require.NotNil(t, m, name)
		return m[1]
	}
	var props []string
	for _, m := range regexp.MustCompile(`\n    \("([a-z0-9-]+)"`).FindAllStringSubmatch(block("PROPS"), -1) {
		props = append(props, m[1])
	}
	require.Len(t, props, Signpost+1)
	for i, name := range map[int]string{Palm: "palm", TreeRound: "tree-round", BushSmall: "bush-small", Saguaro: "saguaro",
		Boulder: "boulder", Cattails: "cattails", TallGrass: "tall-grass", Signpost: "signpost"} {
		assert.Equal(t, name, props[i])
	}
	terrains := regexp.MustCompile(`"([A-Za-z_]+)"`).FindAllStringSubmatch(regexp.MustCompile(`TERRAINS = \[([^\]]*)\]`).FindStringSubmatch(src)[1], -1)
	require.Len(t, terrains, DirtBrown+1)
	assert.Equal(t, DirtBrown+1, Snow)
	assert.Contains(t, src, "snow = atlas.crop")
	assert.Equal(t, "Water", terrains[Water][1])
	assert.Equal(t, "Grass_Dead", terrains[GrassDead][1])
	assert.Contains(t, src, "G_ASPHALT, G_LANE, G_WALK, G_MAT, G_FLOOR, G_WALL, G_TRIM, G_RUG = 0, 1, 2, 18, 66, 69, 72, 86")
}

func TestScenesAreStableAndOnlyDecorate(t *testing.T) {
	for id, m := range game.World {
		a, b := Build(id, m), Build(id, m)
		assert.Equal(t, a, b, "map %d decoration must be deterministic", id)
		assert.Equal(t, m.W*Tile, a.W)
		assert.NotEmpty(t, a.Ground, "map %d", id)
		for _, sp := range a.Objects {
			// Objects stand on the map; their base row decides drawing order against characters.
			assert.True(t, sp.Depth > 0 && sp.Depth <= m.H*Tile+1, "map %d depth %d", id, sp.Depth)
		}
	}
}

func TestAlpineMapsUseSnowArtwork(t *testing.T) {
	for _, id := range []int{13, 20} {
		snow := false
		for _, sp := range Build(id, game.World[id]).Ground {
			snow = snow || sp.Sheet == TerrainSheet && sp.Src.Min.Y == Snow*Tile
		}
		assert.True(t, snow, "%s needs visible snow terrain", game.World[id].Name)
	}
}

func TestTallArtworkKeepsRoadsAndExitsVisible(t *testing.T) {
	tall := []int{Palm, Palm2, PalmTall, PalmTall2, TreeRound, TreeOak, TreeTall, Conifer, ConiferSlim, Cypress, Saguaro, Saguaro2, RockBig}
	for id, m := range game.World {
		for _, sp := range Build(id, m).Objects {
			for _, i := range tall {
				if sp.Sheet != PropSheet || sp.Src != propRect(i) {
					continue
				}
				x, base := (sp.X+propW/2)/Tile, (sp.Depth-1)/Tile
				for dy := 1; dy <= 3; dy++ {
					assert.NotContains(t, []int{game.Road, game.RoadLower, game.Door}, m.Tile(x, base-dy),
						"map %d: tall prop at %d,%d hides a road", id, x, base)
				}
			}
		}
	}
}

func TestBuildingsCoverTheirFootprints(t *testing.T) {
	for _, id := range []int{0, 2, 4, 6, 10, 11, 12, 13} {
		s := Build(id, game.World[id])
		n := 0
		for _, sp := range s.Objects {
			if sp.Sheet == fmt.Sprintf("town-%d.png", id) {
				n++
				// Each building's base sits on the wall row just above the sidewalk.
				assert.Equal(t, 10*Tile, sp.Depth)
			}
		}
		assert.Equal(t, 3, n, "town %d", id)
	}
}
