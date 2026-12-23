package game

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func exitAt(m Map, x, y int) bool {
	for _, e := range m.Exits {
		if e.X == x && e.Y == y {
			return true
		}
	}
	return false
}

func TestExitsLandOnStandableTiles(t *testing.T) {
	for id, m := range World {
		require.Len(t, m.Tiles, m.W*m.H, m.Name)
		require.NotEmpty(t, m.Exits, "%s has no way out", m.Name)
		for _, e := range m.Exits {
			assert.True(t, m.Passable(e.X, e.Y), "%s exit at %d,%d is blocked", m.Name, e.X, e.Y)
			require.True(t, e.To.Map >= 0 && e.To.Map < len(World), "%s exit leads to unknown map %d", m.Name, e.To.Map)
			to := World[e.To.Map]
			assert.NotEqual(t, id, e.To.Map, "%s exit loops back onto itself", m.Name)
			assert.True(t, to.Passable(e.To.X, e.To.Y), "%s exit lands on a blocked tile of %s", m.Name, to.Name)
			assert.False(t, exitAt(to, e.To.X, e.To.Y), "%s exit lands on another exit in %s", m.Name, to.Name)
		}
	}
}

func TestEdgeExitsAreReciprocal(t *testing.T) {
	for id, m := range World {
		for _, e := range m.Exits {
			if m.Tile(e.X, e.Y) == Door {
				continue
			}
			// Stepping back across the border from the arrival tile returns beside the exit.
			back := -1
			for dir := range DX {
				if !World[e.To.Map].Passable(e.To.X+DX[dir], e.To.Y+DY[dir]) {
					continue
				}
				if to, ok := Step(e.To, dir); ok && to.Map == id {
					back = dir
					assert.Equal(t, Pos{id, e.X + DX[dir], e.Y + DY[dir]}, to, "%s exit at %d,%d", m.Name, e.X, e.Y)
				}
			}
			assert.NotEqual(t, -1, back, "%s exit at %d,%d has no way back", m.Name, e.X, e.Y)
		}
	}
}

func TestBordersOnlyOpenThroughExits(t *testing.T) {
	for _, m := range World {
		for y := range m.H {
			for x := range m.W {
				border := x == 0 || y == 0 || x == m.W-1 || y == m.H-1
				if border && m.Passable(x, y) {
					assert.True(t, exitAt(m, x, y), "%s border tile %d,%d leads nowhere", m.Name, x, y)
				}
			}
		}
	}
}

func TestEveryMapIsReachableAndHasPlaces(t *testing.T) {
	assert.True(t, Standable(Start.Map)(Start.X, Start.Y), "start")
	seen := map[int]bool{Start.Map: true}
	for queue := []int{Start.Map}; len(queue) > 0; queue = queue[1:] {
		for _, e := range World[queue[0]].Exits {
			if !seen[e.To.Map] {
				seen[e.To.Map] = true
				queue = append(queue, e.To.Map)
			}
		}
	}
	for id, m := range World {
		assert.True(t, seen[id], "%s is unreachable from the start", m.Name)
		ok := Standable(id)
		for _, n := range m.NPCs {
			bare := m
			bare.NPCs = nil
			assert.True(t, bare.Passable(n.X, n.Y), "%s stands on scenery in %s", n.Name, m.Name)
			near := false
			for dir := range DX {
				near = near || ok(n.X+DX[dir], n.Y+DY[dir])
			}
			assert.True(t, near, "%s in %s cannot be reached", n.Name, m.Name)
			if n.Role == "heal" {
				assert.True(t, ok(n.X, n.Y+1), "%s in %s has no place to respawn in front", n.Name, m.Name)
			}
		}
		for y := range m.H {
			for x := range m.W {
				if m.Tile(x, y) == SignTile {
					assert.True(t, ok(x, y+1) || ok(x, y-1) || ok(x-1, y) || ok(x+1, y), "%s sign at %d,%d", m.Name, x, y)
				}
			}
		}
	}
}

func TestRouteAndRegionData(t *testing.T) {
	require.Len(t, World, 28)
	for id, name := range map[int]string{
		0: "Del Mar", 1: "Sunline", 2: "Key Largo", 3: "Sawgrass", 4: "Palmetto",
		5: "Red Grade", 6: "Mesa Vista", 7: "Water Gym", 8: "Grass Gym", 9: "Fire Gym",
		10: "Carmel", 11: "Sierra Vista", 12: "St. Augustine", 13: "Tahoe",
		22: "Electric Gym", 23: "Flying Gym", 24: "Poison Gym", 25: "Ice Gym",
		26: "Castillo de San Marcos", 27: "Tahoe Ski Lodge",
	} {
		assert.Equal(t, name, World[id].Name, "stable map id %d", id)
	}
	towns := []int{0, 2, 4, 6, 10, 11, 12, 13}
	for _, id := range towns {
		assert.NotNil(t, World[id].Region, "%s is a town", World[id].Name)
	}
	require.Len(t, towns, 8)

	points := map[RegionPoint]string{}
	for id, m := range World {
		if m.Region != nil {
			assert.Empty(t, points[*m.Region], "%s shares a region point", m.Name)
			points[*m.Region] = m.Name
		}
		for n := range Trainers[id] {
			assert.Less(t, id, len(Player{}.ReadyAt), "trainers on %s need cooldown slots", m.Name)
			assert.Less(t, n, len(Player{}.ReadyAt[0]))
			assert.Equal(t, "trainer", m.NPCs[n].Role)
		}
	}
	for _, id := range WildRoutes() {
		m := World[id]
		lo, hi, ok := wildLevels(id)
		assert.True(t, ok && lo > 0 && lo <= hi, "%s levels", m.Name)
		assert.Contains(t, m.Tiles, Brush, "%s has encounters but no tall grass", m.Name)
		for _, slot := range wild[id] {
			assert.Less(t, slot.species, len(Dex))
			assert.Positive(t, slot.weight)
		}
	}
	for _, levels := range [][3]int{{1, 2, 4}, {3, 6, 8}, {5, 10, 12}} {
		lo, hi, _ := wildLevels(levels[0])
		assert.Equal(t, levels[1:], []int{lo, hi}, World[levels[0]].Name)
	}
	for _, levels := range [][3]int{{16, 21, 23}, {17, 27, 29}, {18, 33, 35}, {19, 36, 40}, {20, 40, 44}} {
		lo, hi, ok := wildLevels(levels[0])
		assert.True(t, ok)
		assert.Equal(t, levels[1:], []int{lo, hi}, World[levels[0]].Name)
	}
	assert.True(t, World[12].Tile(24, 11) == Door, "the St. Augustine fort is entered from town")
	assert.True(t, World[26].Tile(16, 7) == Door, "the Poison Gym lies inside the fort")
	assert.True(t, World[13].Tile(25, 9) == Door, "the Tahoe lodge is entered from town")
	assert.True(t, World[27].Tile(16, 7) == Door, "the Ice Gym lies inside the lodge")
}

func TestDirectionsFollowLinks(t *testing.T) {
	assert.Equal(t, "Roads lead north to Orange Grove, east to Overseas Road and west to Sunline.", Directions(0))
	assert.Equal(t, "The road leads south to Alpine Pass.", Directions(13))
}

func TestRelocateMovesSavedPositionsOntoTheCurrentLayout(t *testing.T) {
	assert.Equal(t, Pos{0, 6, 12}, Relocate(Pos{0, 6, 12}), "valid positions are kept")
	assert.Equal(t, Start, Relocate(Pos{99, 4, 4}), "unknown maps restart")
	// Red Grade used to be a 32x24 east-west road; the lawn beside it is now a rock outcrop.
	old := Pos{5, 3, 10}
	require.False(t, Standable(5)(old.X, old.Y))
	got := Relocate(old)
	assert.Equal(t, 5, got.Map)
	assert.True(t, Standable(5)(got.X, got.Y))
	assert.LessOrEqual(t, abs(got.X-old.X)+abs(got.Y-old.Y), 4, "moved to a nearby tile, not %v", got)
	for _, p := range []Pos{{5, 30, 12}, {2, 31, 12}, {0, 0, 11}, {0, 7, 10}, {0, 9, 7}, {3, 500, -3}} {
		got := Relocate(p)
		assert.Equal(t, p.Map, got.Map, "%v", p)
		assert.True(t, Standable(got.Map)(got.X, got.Y), "%v moved to %v", p, got)
	}
}

func abs(n int) int {
	return max(n, -n)
}

func TestTownStaffHaveDistinctIdentitiesAndRoleCues(t *testing.T) {
	raw, err := os.ReadFile("../../art/characters.json")
	require.NoError(t, err)
	var art struct {
		Characters []struct {
			Name   string
			Layers []struct{ File, Color string }
		}
	}
	require.NoError(t, json.Unmarshal(raw, &art))
	worn := func(look int, file, color string) bool {
		for _, l := range art.Characters[look].Layers {
			if strings.Contains(l.File, file) && (color == "" || l.Color == color) {
				return true
			}
		}
		return false
	}
	cues := map[string]func(int) bool{
		"heal": func(look int) bool {
			return worn(look, "longsleeve2_buttoned", "white") && (worn(look, "skirt", "pink") || worn(look, "legs/pants", "pink"))
		},
		"shop":  func(look int) bool { return worn(look, "aprons/overalls", "") },
		"guide": func(look int) bool { return worn(look, "shortsleeve_cardigan", "maroon") },
	}
	names, looks := map[string]bool{}, map[int]bool{}
	towns := map[string]int{}
	for id, m := range World {
		for _, n := range m.NPCs {
			if n.Role != "heal" && n.Role != "shop" && n.Role != "guide" {
				continue
			}
			towns[n.Role]++
			assert.False(t, names[n.Name], "%s repeats in %s", n.Name, m.Name)
			assert.False(t, looks[n.Look], "%s reuses look %d", n.Name, n.Look)
			names[n.Name], looks[n.Look] = true, true
			require.Less(t, n.Look, len(art.Characters), n.Name)
			assert.True(t, cues[n.Role](n.Look), "%s (map %d) wears the %s uniform", n.Name, id, n.Role)
			if n.Role == "heal" {
				assert.Contains(t, n.Text, "fully restored", n.Name)
			}
		}
	}
	assert.GreaterOrEqual(t, towns["heal"], 8)
	assert.GreaterOrEqual(t, towns["shop"], 8)
}
