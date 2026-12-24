package game

import (
	"encoding/json"
	"os"
	"slices"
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
	// Tiles behind roofs and canopies were blocked while collision followed the art; they are
	// ground again, so riders saved there stay put. A big rock's spreading base stays solid.
	for _, p := range []Pos{{2, 18, 3}, {4, 24, 2}, {6, 15, 3}} {
		assert.Equal(t, p, Relocate(p))
	}
	got = Relocate(Pos{5, 1, 12})
	assert.Equal(t, Pos{5, 1, 13}, got, "moved off the rock's base to the nearest ground")
	// Old town streets now under Sierra Vista's rock ledges and St. Augustine's moat, and ground
	// south of the compacted towns' new edges, are among the samples.
	for _, p := range []Pos{{5, 30, 12}, {2, 31, 12}, {0, 0, 11}, {0, 7, 10}, {0, 9, 7}, {3, 500, -3}, {2, 25, 5}, {4, 25, 4}, {6, 1, 9}, {6, 7, 10}, {10, 5, 13}, {11, 9, 10}, {12, 21, 11}, {13, 27, 12}} {
		got := Relocate(p)
		assert.Equal(t, p.Map, got.Map, "%v", p)
		assert.True(t, Standable(got.Map)(got.X, got.Y), "%v moved to %v", p, got)
	}
}

func TestRespawnPointsStayBesideANurse(t *testing.T) {
	for id, m := range World {
		for _, n := range m.NPCs {
			if n.Role != "heal" {
				continue
			}
			front := Pos{id, n.X, n.Y + 1}
			got, moved := RelocateRespawn(front)
			assert.Equal(t, front, got, "%s", m.Name)
			assert.False(t, moved)
			// A respawn saved beside where an older layout's nurse stood comes back to her.
			old := Pos{id, m.Landing.X, m.Landing.Y}
			got, moved = RelocateRespawn(old)
			assert.True(t, moved, "%s", m.Name)
			assert.Equal(t, front, got, "%s", m.Name)
		}
	}
	got, moved := RelocateRespawn(Pos{99, 1, 1})
	assert.Equal(t, Start, got)
	assert.True(t, moved)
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
			if n.Role == "local" {
				// Townsfolk wear no staff uniform, so riders don't mistake them for one.
				for role, cue := range cues {
					assert.False(t, cue(n.Look), "%s (map %d) wears the %s uniform", n.Name, id, role)
				}
			}
			if n.Role != "heal" && n.Role != "shop" && n.Role != "guide" && n.Role != "local" {
				continue
			}
			towns[n.Role]++
			assert.False(t, names[n.Name], "%s repeats in %s", n.Name, m.Name)
			assert.False(t, looks[n.Look], "%s reuses look %d", n.Name, n.Look)
			names[n.Name], looks[n.Look] = true, true
			require.Less(t, n.Look, len(art.Characters), n.Name)
			if cue, ok := cues[n.Role]; ok {
				assert.True(t, cue(n.Look), "%s (map %d) wears the %s uniform", n.Name, id, n.Role)
			}
			if n.Role == "heal" {
				assert.Contains(t, n.Text, "fully restored", n.Name)
			}
		}
	}
	assert.GreaterOrEqual(t, towns["heal"], 8)
	assert.GreaterOrEqual(t, towns["shop"], 8)
}

// spawn is where a rider first appears on map id: the start, a fast-travel landing or the
// first arrival.
func spawn(id int) Pos {
	if p, ok := MapLanding(id); ok {
		return p
	}
	if Start.Map == id {
		return Start
	}
	return Arrivals(id)[0]
}

// TestEveryMapConnectsFromItsSpawn walks each map from its spawn point without leaving it, and
// checks that every exit, door, arrival, NPC, sign, nurse respawn spot and fast-travel landing
// can be reached on foot.
func TestEveryMapConnectsFromItsSpawn(t *testing.T) {
	for id, m := range World {
		from := spawn(id)
		require.True(t, m.Passable(from.X, from.Y), "%s spawn %v", m.Name, from)
		seen := map[Pos]bool{from: true}
		for queue := []Pos{from}; len(queue) > 0; queue = queue[1:] {
			for dir := range DX {
				to, ok := m.Step(queue[0], dir)
				if ok && to.Map == id && !seen[to] {
					seen[to] = true
					queue = append(queue, to)
				}
			}
		}
		near := func(x, y int) bool {
			for dir := range DX {
				if seen[Pos{id, x + DX[dir], y + DY[dir]}] {
					return true
				}
			}
			return false
		}
		for _, e := range m.Exits {
			assert.True(t, near(e.X, e.Y), "%s exit at %d,%d cannot be reached from %v", m.Name, e.X, e.Y, from)
		}
		for _, a := range Arrivals(id) {
			assert.True(t, seen[a], "%s arrival %v cannot be reached from %v", m.Name, a, from)
		}
		for _, n := range m.NPCs {
			assert.True(t, near(n.X, n.Y), "%s in %s cannot be talked to from %v", n.Name, m.Name, from)
			if n.Role == "heal" {
				assert.True(t, seen[Pos{id, n.X, n.Y + 1}], "%s in %s respawns riders on %d,%d", n.Name, m.Name, n.X, n.Y+1)
			}
		}
		for y := range m.H {
			for x := range m.W {
				if m.Tile(x, y) == SignTile || m.Tile(x, y) == Door {
					assert.True(t, near(x, y), "%s %d,%d cannot be reached", m.Name, x, y)
				}
			}
		}
		if m.Landing != nil {
			assert.True(t, seen[Pos{id, m.Landing.X, m.Landing.Y}], "%s landing", m.Name)
		}
	}
}

// TestSceneryCollidesAtItsFootprint checks the shared collision metadata on every map: the
// ground a prop or building stands on is solid, while the ground under a canopy, roof or other
// tall art above it stays walkable.
func TestSceneryCollidesAtItsFootprint(t *testing.T) {
	for id, m := range World {
		over := m.Overhang(id)
		for y := range m.H {
			for x := range m.W {
				if p := m.Prop(id, x, y); p != NoProp && !walkable(m.Tile(x, y)) {
					assert.False(t, m.Passable(x, y), "%s: the base of prop %d at %d,%d", m.Name, p, x, y)
				}
				i := y*m.W + x
				if walkable(m.Tile(x, y)) && !m.Footprint[i] && over[i] >= Hidden && !npcAt(m, x, y) {
					assert.True(t, m.Passable(x, y), "%s: %d,%d is only covered by art above", m.Name, x, y)
				}
			}
		}
		for _, b := range m.Buildings(id) {
			for y := b.Y; y < b.Y+b.H; y++ {
				for x := b.X; x < b.X+b.W; x++ {
					if m.Tile(x, y) != Door {
						assert.False(t, m.Passable(x, y), "%s: building wall or roof at %d,%d", m.Name, x, y)
					}
				}
			}
		}
	}
	// Riders walk behind roofs and tree canopies.
	for _, p := range []Pos{{2, 15, 3}, {4, 24, 2}, {10, 15, 2}, {12, 8, 3}, {13, 23, 4}} {
		m := World[p.Map]
		assert.True(t, Standable(p.Map)(p.X, p.Y), "%s %d,%d", m.Name, p.X, p.Y)
		assert.GreaterOrEqual(t, m.Overhang(p.Map)[p.Y*m.W+p.X], Hidden, "%s %d,%d is behind scenery", m.Name, p.X, p.Y)
	}
	// The same prop spreads the same base wherever it stands: a big rock beside a route is as
	// wide as one in town.
	for _, id := range []int{5, 6, 11} {
		m := World[id]
		for y := range m.H {
			for x := range m.W {
				if m.Prop(id, x, y) == PropRockBig {
					assert.False(t, m.Passable(x-1, y) || m.Passable(x+1, y), "%s: rock at %d,%d can be walked through", m.Name, x, y)
				}
			}
		}
	}
}

func npcAt(m Map, x, y int) bool {
	for _, n := range m.NPCs {
		if n.X == x && n.Y == y {
			return true
		}
	}
	return false
}

// TestTownsOpenedUp compares each town's reachable ground with the counts recorded while
// collision still covered every tile the art hid.
func TestTownsOpenedUp(t *testing.T) {
	before := map[int]int{0: 373, 2: 211, 4: 303, 6: 272, 10: 267, 11: 306, 12: 180, 13: 223}
	for id, was := range before {
		ok, n := Standable(id), 0
		for y := range World[id].H {
			for x := range World[id].W {
				if ok(x, y) {
					n++
				}
			}
		}
		assert.GreaterOrEqual(t, n*100, was*115, "%s: %d reachable tiles, %d before", World[id].Name, n, was)
	}
}

// TestNoVisibleGroundIsOutOfReach catches enclosed nooks: walkable ground a rider can see on an
// outdoor map must be reachable. Ground fully hidden under a treeline or roof may stay sealed.
func TestNoVisibleGroundIsOutOfReach(t *testing.T) {
	for id, m := range World {
		if !m.Outdoors() {
			continue
		}
		ok, over := Standable(id), m.Overhang(id)
		for y := range m.H {
			for x := range m.W {
				if m.Passable(x, y) && !ok(x, y) && !exitAt(m, x, y) && over[y*m.W+x] < Hidden {
					t.Errorf("%s: %d,%d looks walkable but cannot be reached", m.Name, x, y)
				}
			}
		}
	}
}

func TestFootprintsTravelWithTheMap(t *testing.T) {
	raw, err := json.Marshal(World[2])
	require.NoError(t, err)
	var m Map
	require.NoError(t, json.Unmarshal(raw, &m))
	assert.Equal(t, World[2].Footprint, m.Footprint)
	assert.True(t, m.Passable(15, 3), "clients let riders behind Key Largo's shop too")
	assert.False(t, m.Passable(15, 4), "but not onto their roofs")
}

// walk lists the tiles reachable on foot from start, staying on maps that keep reports true.
func walk(start Pos, keep func(id int) bool) map[Pos]bool {
	seen := map[Pos]bool{start: true}
	for queue := []Pos{start}; len(queue) > 0; queue = queue[1:] {
		for dir := range DX {
			to, ok := World[queue[0].Map].Step(queue[0], dir)
			if ok && keep(to.Map) && !seen[to] {
				seen[to] = true
				queue = append(queue, to)
			}
		}
	}
	return seen
}

// beside reports whether a rider who reached seen can stand next to tile (x, y) of map id.
func beside(seen map[Pos]bool, id, x, y int) bool {
	for dir := range DX {
		if seen[Pos{id, x + DX[dir], y + DY[dir]}] {
			return true
		}
	}
	return false
}

// TestTownServicesAreReachableFromEveryWayIn starts in each town at its spawn and at every
// arrival from another map, and walks the town and the buildings it leads into. The nurse,
// the clerk and, outside Del Mar, a gym leader must all be within reach from each of them.
func TestTownServicesAreReachableFromEveryWayIn(t *testing.T) {
	gyms := 0
	for id, m := range World {
		if !m.Outdoors() || !m.Town() {
			continue
		}
		for _, from := range append([]Pos{spawn(id)}, Arrivals(id)...) {
			seen := walk(from, func(to int) bool { return to == id || !World[to].Outdoors() })
			for _, role := range []string{"heal", "shop"} {
				i := slices.IndexFunc(m.NPCs, func(n NPC) bool { return n.Role == role })
				require.GreaterOrEqual(t, i, 0, "%s has no %s", m.Name, role)
				n := m.NPCs[i]
				assert.True(t, beside(seen, id, n.X, n.Y), "%s: %s cannot be reached from %v", m.Name, n.Name, from)
			}
			if id == Start.Map {
				continue
			}
			leader := false
			for gym, trainers := range Trainers {
				for i, tr := range trainers {
					n := World[gym].NPCs[i]
					leader = leader || tr.Badge > 0 && beside(seen, gym, n.X, n.Y)
				}
			}
			assert.True(t, leader, "%s: no gym leader can be reached from %v", m.Name, from)
			if from == spawn(id) && leader {
				gyms++
			}
		}
	}
	assert.Equal(t, len(BadgeNames), gyms)
}

// TestEveryConnectionLeadsBack follows each exit and checks that the rider can walk back the
// way they came, onto the part of the map they left.
func TestEveryConnectionLeadsBack(t *testing.T) {
	for id, m := range World {
		for _, e := range m.Exits {
			there := walk(e.To, func(to int) bool { return to == e.To.Map })
			back := false
			for _, f := range World[e.To.Map].Exits {
				if f.To.Map != id || !beside(there, e.To.Map, f.X, f.Y) {
					continue
				}
				here := walk(f.To, func(to int) bool { return to == id })
				back = back || beside(here, id, e.X, e.Y)
			}
			assert.True(t, back, "%s exit at %d,%d to %s has no way back", m.Name, e.X, e.Y, World[e.To.Map].Name)
		}
	}
}

// TestOutdoorDoorsOpenOntoTheStreet checks that every building door outdoors is entered from
// a standable tile in front of it, never only from the side.
func TestOutdoorDoorsOpenOntoTheStreet(t *testing.T) {
	for id, m := range World {
		if !m.Outdoors() {
			continue
		}
		ok := Standable(id)
		for y := range m.H {
			for x := range m.W {
				if m.Tile(x, y) == Door {
					assert.True(t, exitAt(m, x, y), "%s door at %d,%d leads nowhere", m.Name, x, y)
					assert.True(t, ok(x, y+1), "%s door at %d,%d is blocked in front", m.Name, x, y)
				}
			}
		}
	}
}

// TestTownsKeepOnlyTheirServices checks that every town draws exactly its gameplay buildings:
// one clinic, one shop and, except in Del Mar, one building whose door leads to a gym.
func TestTownsKeepOnlyTheirServices(t *testing.T) {
	towns, gyms := 0, 0
	for id, m := range World {
		if !m.Outdoors() || !m.Town() {
			continue
		}
		towns++
		kinds, entrances := map[string]int{}, 0
		for _, s := range buildingSpecs[id] {
			kinds[s.Kind]++
			if s.door() < 0 {
				continue
			}
			badge := 0
			for _, e := range m.Exits {
				if e.X == s.X+s.door() && e.Y == s.Y+s.H-1 {
					badge, _ = gymInFacility(e.To.Map, map[int]bool{})
				}
			}
			assert.Positive(t, badge, "%s: the %s at %d,%d does not lead to a gym", m.Name, s.Kind, s.X, s.Y)
			entrances++
		}
		assert.Equal(t, 1, kinds["clinic"], "%s clinics", m.Name)
		assert.Equal(t, 1, kinds["shop"], "%s shops", m.Name)
		want := 1
		if id == Start.Map {
			want = 0
		}
		assert.Equal(t, want, entrances, "%s gym entrances", m.Name)
		assert.Len(t, buildingSpecs[id], 2+entrances, "%s has buildings with nothing inside", m.Name)
		gyms += entrances
	}
	assert.Equal(t, 8, towns)
	assert.Equal(t, len(BadgeNames), gyms)
}

// clearance marks the tiles of map id that lie inside some fully open k×k square, so a rider
// keeping to them always has at least k tiles of room side to side. NPCs count as obstacles.
func clearance(m Map, k int) []bool {
	wide := make([]bool, m.W*m.H)
	for y := 0; y+k <= m.H; y++ {
		for x := 0; x+k <= m.W; x++ {
			open := true
			for i := 0; i < k*k && open; i++ {
				open = m.Passable(x+i%k, y+i/k)
			}
			for i := 0; open && i < k*k; i++ {
				wide[(y+i/k)*m.W+x+i%k] = true
			}
		}
	}
	return wide
}

// steps is the length of the shortest walk on map m from a to b keeping to allowed tiles, or -1.
func steps(m Map, a, b Pos, allowed []bool) int {
	dist := map[Pos]int{a: 0}
	for queue := []Pos{a}; len(queue) > 0; queue = queue[1:] {
		p := queue[0]
		if p.X == b.X && p.Y == b.Y {
			return dist[p]
		}
		for dir := range DX {
			x, y := p.X+DX[dir], p.Y+DY[dir]
			q := Pos{p.Map, x, y}
			if x < 0 || y < 0 || x >= m.W || y >= m.H || !m.Passable(x, y) || exitAt(m, x, y) {
				continue
			}
			if _, ok := dist[q]; ok || allowed != nil && !allowed[y*m.W+x] && (x != b.X || y != b.Y) {
				continue
			}
			dist[q] = dist[p] + 1
			queue = append(queue, q)
		}
	}
	return -1
}

// TestPrimaryRoutesAreWide walks every town from each way in (map edges, gym doors and the
// game start) to the tile a rider stands on to use the clinic, the shop and the gym door. Each
// route must exist through tiles with 3×3 open room around them and be no more than a few
// steps longer than the narrowest shortcut, so main streets are wide, direct and free of
// props and people. The three tiles in front of each clinic and shop counter stay clear.
func TestPrimaryRoutesAreWide(t *testing.T) {
	for id, m := range World {
		if !m.Outdoors() || !m.Town() {
			continue
		}
		var goals []Pos
		for _, n := range m.NPCs {
			if n.Role == "heal" || n.Role == "shop" {
				goals = append(goals, Pos{id, n.X, n.Y + 1})
			}
		}
		for _, s := range buildingSpecs[id] {
			if s.door() >= 0 {
				goals = append(goals, Pos{id, s.X + s.door(), s.Y + s.H})
			} else {
				for dy := range 3 {
					x, y := s.X+s.W/2, s.Y+s.H+dy
					assert.True(t, walkable(m.Tile(x, y)) && !m.Footprint[y*m.W+x], "%s: %s front %d,%d is blocked", m.Name, s.Kind, x, y)
				}
			}
		}
		wide := clearance(m, 3)
		for _, from := range Arrivals(id) {
			assert.True(t, wide[from.Y*m.W+from.X], "%s: arrival %d,%d is cramped", m.Name, from.X, from.Y)
			for _, to := range goals {
				plain, roomy := steps(m, from, to, nil), steps(m, from, to, wide)
				require.GreaterOrEqual(t, plain, 0, "%s: %v cannot reach %v", m.Name, from, to)
				if assert.GreaterOrEqual(t, roomy, 0, "%s: no wide route from %d,%d to %d,%d", m.Name, from.X, from.Y, to.X, to.Y) {
					assert.LessOrEqual(t, roomy, plain+4, "%s: the wide route from %d,%d to %d,%d detours", m.Name, from.X, from.Y, to.X, to.Y)
				}
			}
		}
	}
}
