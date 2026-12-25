package scenery

import (
	"fmt"
	"os"
	"regexp"
	"slices"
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
	require.Len(t, props, game.PropBushSmallSnow+1)
	for i, name := range map[int]string{Palm: "palm", TreeRound: "tree-round", BushSmall: "bush-small", Saguaro: "saguaro",
		Boulder: "boulder", Cattails: "cattails", TallGrass: "tall-grass", Signpost: "signpost", game.PropBench: "bench",
		game.PropFountain: "fountain", game.PropUrns: "urns", game.PropStallBlue: "stall-blue", game.PropBoat: "boat",
		game.PropPotFlowers2: "pot-flowers2", game.PropBushSnow: "bush-snow", game.PropBushSmallSnow: "bush-small-snow"} {
		assert.Equal(t, name, props[i])
	}
	terrains := regexp.MustCompile(`"([A-Za-z_]+)"`).FindAllStringSubmatch(regexp.MustCompile(`TERRAINS = \[([^\]]*)\]`).FindStringSubmatch(src)[1], -1)
	require.Len(t, terrains, DirtBrown+1)
	assert.Equal(t, DirtBrown+1, Snow)
	assert.Contains(t, src, "snow = atlas.crop")
	assert.Equal(t, Snow+1, Lagoon)
	assert.Contains(t, src, "(len(TERRAINS) + 1) * T))\n    sand_row")
	assert.Equal(t, Lagoon+1, SandWhite)
	assert.Contains(t, src, "(len(TERRAINS) + 2) * T))\n    save(atlas, \"terrain\")")
	later := regexp.MustCompile(`"([A-Za-z_]+)"`).FindAllStringSubmatch(regexp.MustCompile(`LATER = \[([^\]]*)\]`).FindStringSubmatch(src)[1], -1)
	require.Len(t, later, Mudstone-SandWhite)
	assert.Equal(t, "Stone_White", later[StoneWhite-SandWhite-1][1])
	assert.Equal(t, "Mudstone_Gray", later[Mudstone-SandWhite-1][1])
	assert.Contains(t, src, `("Water", "Water_Green", "Lagoon")`)
	assert.Equal(t, "Water", terrains[Water][1])
	assert.Equal(t, "Grass_Dead", terrains[GrassDead][1])
	assert.Contains(t, src, "G_ASPHALT, G_LANE, G_WALK, G_MAT, G_FLOOR, G_WALL, G_TRIM, G_RUG = 0, 1, 2, 18, 66, 69, 72, 86")
	assert.Contains(t, src, fmt.Sprintf("G_ARROW = %d", gArrow))
	assert.Contains(t, src, fmt.Sprintf("G_PLAZA = %d", gPlaza))
	assert.Contains(t, src, fmt.Sprintf("G_DECK = %d", gDeck))
	assert.Contains(t, src, fmt.Sprintf("G_PLAZA2 = %d", gPlaza2))
	// Paving pieces are cut to StoneTan's outline, so shore() edges paved coasts with its foam.
	assert.Contains(t, src, `PAVING_SHAPE = "Stone_Tan"`)
	assert.Equal(t, "Stone_Tan", terrains[StoneTan][1])
	assert.Contains(t, src, `FENCES = ["hedge", "Fence 4_Picket", "Fence 1_Beam", "Fence 5_Rope", "Fence 8_Rock"]`)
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

// Paving joins the terrain corner grid like a route's path: lawns overlap its edge with their
// fringe, and it overlaps the paths it meets with its own rounded outline.
func TestPavingCornersFollowTerrainEdges(t *testing.T) {
	P, G, D := Paving+4, Grass, DirtBrown
	for name, c := range map[string]struct {
		layer int
		tiles [4]int // NW, NE, SW, SE
		want  int
	}{
		"inside a plaza":                     {P, [4]int{P, P, P, P}, 15},
		"straight edge under a lawn":         {P, [4]int{P, P, G, G}, 15},
		"convex corner under a lawn":         {P, [4]int{P, G, G, G}, 15},
		"lawn over a straight edge":          {G, [4]int{P, P, G, G}, 12},
		"lawn over a convex corner":          {G, [4]int{P, G, G, G}, 14},
		"straight edge over a path":          {P, [4]int{P, P, D, D}, 3},
		"convex corner over a path":          {P, [4]int{D, D, D, P}, 8},
		"concave corner over a path":         {P, [4]int{P, P, P, D}, 7},
		"path under a plaza":                 {D, [4]int{P, D, D, D}, 15},
		"plaza, lawn and path intersection":  {P, [4]int{P, G, D, D}, 1},
		"path joining a plaza between lawns": {P, [4]int{G, P, G, D}, 2},
		"no paving along a lawn's fringe":    {P, [4]int{D, G, D, G}, 0},
		"no paving under open lawn":          {P, [4]int{G, G, G, G}, 0},
	} {
		assert.Equal(t, c.want, cornerMask(c.layer, c.tiles), name)
	}
}

// Plazas are painted with their town's paving on every corner they touch and nowhere else, and
// painting them leaves the map's tiles untouched.
func TestPavingCoversPlazasOnly(t *testing.T) {
	plazas := 0
	for id, m := range game.World {
		if m.Region == nil {
			continue
		}
		tiles := slices.Clone(m.Tiles)
		s := Build(id, m)
		require.Equal(t, tiles, m.Tiles, m.Name)
		style := themes[clamp(m.Theme, 0, len(themes)-1)].plaza
		first := plazaPiece(style)
		drawn := map[[2]int]bool{}
		for _, sp := range s.Ground {
			if sp.Sheet != GroundSheet || (sp.X+Tile/2)%Tile != 0 || (sp.Y+Tile/2)%Tile != 0 {
				continue
			}
			i := groundIndex(sp)
			if i >= gPlaza && i < gDeck || i >= gPlaza2 && i < gPlaza2+32 {
				require.True(t, i > first && i < first+16, "%s: paving style %d", m.Name, i)
				drawn[[2]int{(sp.X + Tile/2) / Tile, (sp.Y + Tile/2) / Tile}] = true
			}
		}
		for j := 0; j <= m.H; j++ {
			for i := 0; i <= m.W; i++ {
				near := false
				for _, c := range [4][2]int{{i - 1, j - 1}, {i, j - 1}, {i - 1, j}, {i, j}} {
					x, y := clamp(c[0], 0, m.W-1), clamp(c[1], 0, m.H-1)
					k := surface(m, x, y)
					if k == game.Edge {
						k = surface(m, clamp(x, 1, m.W-2), clamp(y, 1, m.H-2))
					}
					near = near || k == game.Plaza || paved(m, x, y) && (k == game.Door || town(m) && (k == game.Road || k == game.RoadLower || k == game.Walk))
				}
				assert.Equal(t, near, drawn[[2]int{i, j}], "%s: paving at corner %d,%d", m.Name, i, j)
				if near {
					plazas++
				}
			}
		}
	}
	assert.Positive(t, plazas)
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
		m := game.World[id]
		var depths []int
		for _, sp := range Build(id, m).Objects {
			if sp.Sheet == fmt.Sprintf("town-%d.png", id) {
				depths = append(depths, sp.Depth)
			}
		}
		var want []int
		for _, b := range m.Buildings(id) {
			// Each building's base sits on its footprint's bottom row.
			want = append(want, (b.Y+b.H)*Tile)
		}
		assert.Equal(t, want, depths, "town %d", id)
		assert.GreaterOrEqual(t, len(depths), 2, "town %d", id)
		assert.Len(t, m.Buildings(id), len(game.BuildingSpecs(id)), "town %d draws every building it describes", id)
	}
}

func groundIndex(sp Sprite) int {
	return sp.Src.Min.Y/Tile*16 + sp.Src.Min.X/Tile
}

func isRoad(t int) bool { return t == game.Road || t == game.RoadLower }

func TestSideStreetsRunThroughSidewalksAtIntersections(t *testing.T) {
	crossings := 0
	for id, m := range game.World {
		if m.Region == nil {
			continue
		}
		for y := range m.H {
			for x := range m.W {
				// A sidewalk strip across a street would draw a curb straight through it.
				if m.Tile(x, y) == game.Walk {
					assert.False(t, isRoad(m.Tile(x, y-1)) && isRoad(m.Tile(x, y+1)), "%s: sidewalk cuts the street at %d,%d", m.Name, x, y)
					assert.False(t, isRoad(m.Tile(x-1, y)) && isRoad(m.Tile(x+1, y)), "%s: sidewalk cuts the street at %d,%d", m.Name, x, y)
				}
			}
		}
		if !town(m) {
			continue
		}
		s := Build(id, m)
		for _, sp := range s.Ground {
			if sp.Sheet != GroundSheet {
				continue
			}
			x, y, i := sp.X/Tile, sp.Y/Tile, groundIndex(sp)
			if i >= gWalk && i < gWalk+16 {
				assert.False(t, isRoad(m.Tile(x, y)), "%s: sidewalk drawn over the street at %d,%d", m.Name, x, y)
			}
			if i == gLane {
				// Lane dashes straddle the two lanes, half a tile above the lower lane.
				lower := (sp.Y + Tile/2) / Tile
				assert.False(t, crossing(m, x, lower), "%s: center line runs through the crossing at %d,%d", m.Name, x, lower)
			}
		}
		for y := range m.H {
			for x := range m.W {
				if !crossing(m, x, y) {
					continue
				}
				crossings++
				sign := false
				for dy := -4; dy <= 4; dy++ {
					for dx := -4; dx <= 4; dx++ {
						sign = sign || m.Tile(x+dx, y+dy) == game.SignTile
					}
				}
				assert.True(t, sign, "%s: the side street at %d,%d needs a signpost naming where it leads", m.Name, x, y)
			}
		}
	}
	// Redesigned towns favour footpaths and plazas over two-lane streets, so few crossings remain.
	assert.GreaterOrEqual(t, crossings, 2, "towns' side streets meet the main street")
}

// Every way off an outdoor map is a visible path joined to the rest of the map's paths, and
// anything painted as pavement can be walked on.
func TestEdgeExitsFollowVisiblePaths(t *testing.T) {
	for id, m := range game.World {
		if m.Region == nil {
			continue
		}
		path := func(x, y int) bool {
			switch m.Tile(x, y) {
			case game.Road, game.RoadLower, game.Walk, game.Door, game.Path, game.Plaza, game.Deck:
				return true
			}
			return false
		}
		var exits []game.Pos
		for _, e := range m.Exits {
			if edgeSide(m, e.X, e.Y) >= 0 {
				exits = append(exits, game.Pos{Map: id, X: e.X, Y: e.Y})
			}
		}
		require.NotEmpty(t, exits, m.Name)
		seen := map[game.Pos]bool{exits[0]: true}
		for queue := []game.Pos{exits[0]}; len(queue) > 0; queue = queue[1:] {
			for dir := range game.DX {
				n := game.Pos{Map: id, X: queue[0].X + game.DX[dir], Y: queue[0].Y + game.DY[dir]}
				if path(n.X, n.Y) && !seen[n] {
					seen[n] = true
					queue = append(queue, n)
				}
			}
		}
		for _, e := range exits {
			assert.True(t, path(e.X, e.Y), "%s: exit at %d,%d is not on a road", m.Name, e.X, e.Y)
			assert.True(t, seen[e], "%s: exit at %d,%d is cut off from the other roads", m.Name, e.X, e.Y)
		}
		for _, n := range m.NPCs {
			if n.Role == "heal" {
				assert.True(t, seen[game.Pos{Map: id, X: n.X, Y: n.Y + 1}], "%s: the road out does not pass the nurse", m.Name)
			}
		}

		s := Build(id, m)
		arrows := map[game.Pos]int{}
		for _, sp := range s.Ground {
			if sp.Sheet != GroundSheet || sp.Src.Dx() != Tile || sp.X%Tile != 0 || sp.Y%Tile != 0 {
				continue
			}
			x, y, i := sp.X/Tile, sp.Y/Tile, groundIndex(sp)
			if i == gAsphalt || i >= gWalk && i < gWalk+16 || i >= gArrow && i < gArrow+4 {
				bare := m
				bare.NPCs = nil
				assert.True(t, bare.Passable(x, y) || m.Tile(x, y) == game.SignTile || game.Decoration(m.Tile(x, y)) || doorway(m, x, y), "%s: pavement drawn on a blocked tile at %d,%d", m.Name, x, y)
			}
			if i >= gArrow && i < gArrow+4 {
				arrows[game.Pos{Map: id, X: x, Y: y}] = i - gArrow
			}
		}
		if !town(m) {
			continue
		}
		for _, e := range exits {
			side := edgeSide(m, e.X, e.Y)
			in := game.Pos{Map: id, X: e.X - game.DX[side], Y: e.Y - game.DY[side]}
			dir, ok := arrows[in]
			assert.True(t, ok && dir == side, "%s: exit at %d,%d needs an arrow pointing off the map", m.Name, e.X, e.Y)
		}
	}
}

// Every door a rider can walk through on a town's buildings can swing open.
func TestBuildingDoorsCanSwing(t *testing.T) {
	for _, id := range []int{2, 4, 6, 10, 11, 12, 13} {
		m := game.World[id]
		s := Build(id, m)
		for _, d := range s.Doors {
			require.Equal(t, DoorSheet, d.Sprite.Sheet)
			require.Equal(t, game.Door, m.Tile(d.X, d.Y), "town %d door at %d,%d", id, d.X, d.Y)
		}
		n := 0
		for _, b := range m.Buildings(id) {
			if b.Door < 0 {
				continue
			}
			x, y := b.X+b.Door, b.Y+b.H-1
			if m.Tile(x, y) == game.Door {
				n++
			}
		}
		assert.Len(t, s.Doors, n, "town %d", id)
		assert.Positive(t, n, "town %d has a door with art", id)
	}
}

// Tall grass is drawn by tile so the client can rustle the tile a rider steps into, and the
// coast has foam.
func TestGrassAndShoreAnimate(t *testing.T) {
	grass, foam := 0, 0
	for id, m := range game.World {
		s := Build(id, m)
		for _, sp := range s.Objects {
			if Rustles(sp) {
				x, y := GrassTile(sp)
				require.Equal(t, game.Brush, m.Tile(x, y), "map %d grass at %d,%d", id, x, y)
				grass++
			}
		}
		for _, sp := range s.Foam {
			require.Equal(t, ShoreSheet, sp.Sheet)
			require.LessOrEqual(t, sp.Src.Max.Y, (rippleRow+1)*Tile)
			foam++
		}
	}
	assert.Positive(t, grass)
	assert.Positive(t, foam)
	assert.NotEmpty(t, Build(2, game.World[2]).Foam, "Key Largo's shore has foam")
}

// Objects draw in order of the row their base stands on, so a rider behind a tree or roof is
// covered by it and a rider in front covers its trunk or walls.
func TestObjectsSortByTheirBase(t *testing.T) {
	const y = 10 * Tile
	tree := Sprite{Sheet: "tree", Y: y - 3*Tile, Depth: y + Tile}
	roof := Sprite{Sheet: "building", Y: y - 4*Tile, Depth: y + 3*Tile}
	door := Sprite{Sheet: "door", Depth: y + 3*Tile, Layer: LayerDoor}
	grass := Sprite{Sheet: "grass", Depth: y + Tile, Layer: LayerOverlay}
	behind := PersonAt(1, 0, y-Tile, 0, 0)
	beside := PersonAt(2, 0, y, 0, 0)
	walking := PersonAt(3, 0, y+Tile/2, 0, 0)
	atDoor := PersonAt(4, 0, y+2*Tile, 3, 0)
	objects := []Sprite{atDoor, grass, door, roof, walking, beside, tree, behind}
	SortObjects(objects)
	assert.Equal(t, []Sprite{behind, tree, beside, grass, walking, roof, door, atDoor}, objects)
	assert.Zero(t, Compare(tree, tree))
}
