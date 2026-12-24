package game

import "slices"

// Props index the scenery artwork in props.png, matching tools/assetgen/lpc.py. Package game
// chooses which prop stands on each tile so collision can account for the art's full
// footprint; package scenery only draws the choice.
const (
	PropPalm = iota
	PropPalm2
	PropPalmTall
	PropPalmTall2
	PropTreeRound
	PropTreeOak
	PropTreeSmall
	PropTreeTall
	PropConifer
	PropConiferSlim
	PropCypress
	PropBush
	PropBushSmall
	PropSaguaro
	PropSaguaro2
	PropCactus
	PropPricklyPear
	PropBoulder
	PropBoulder2
	PropRockPile
	PropRockRound
	PropRockBig
	PropBoulderGray
	PropRockPileGray
	PropCattails
	PropCattails2
	PropReeds
	PropTallGrass
	PropTallGrass2
	PropSignpost
	PropBench
	PropLamp
	PropFountain
	PropWell
	PropStatue
	PropTable
	PropBarrels
	PropCrates
	PropSacks
	PropUrns
	PropHay
	PropFirewood
	PropStallOrange
	PropStallGreen
	PropStallBlue
	PropBoat
	PropPotFlowers
	PropPotFlowers2
	PropBushSnow
	PropBushSmallSnow
	NoProp = -1
)

// Shade is the percentage of a character's body that a prop's art hides when the character
// stands DX, DY tiles from the prop's base tile.
type Shade struct{ DX, DY, Pct int }

// Footprints were measured from props.png with the jitter given to map-edge props; offsets
// hiding less than a tenth of the body are left out. Rows above a prop are drawn over the
// character; same-row art is drawn beneath it.
var Footprints = [...][]Shade{
	PropPalm:         {{-1, -1, 19}, {0, -1, 66}, {1, -1, 10}, {-1, -2, 55}, {0, -2, 90}, {1, -2, 54}, {-1, -3, 26}, {0, -3, 28}, {1, -3, 32}},
	PropPalm2:        {{-1, -1, 14}, {0, -1, 69}, {1, -1, 20}, {-1, -2, 62}, {0, -2, 87}, {1, -2, 53}, {-1, -3, 30}, {0, -3, 20}, {1, -3, 19}},
	PropPalmTall:     {{0, -1, 66}, {-1, -2, 61}, {0, -2, 97}, {1, -2, 43}, {-1, -3, 83}, {0, -3, 99}, {1, -3, 64}, {-1, -4, 27}, {0, -4, 41}, {1, -4, 24}},
	PropPalmTall2:    {{0, -1, 67}, {-1, -2, 46}, {0, -2, 95}, {1, -2, 58}, {-1, -3, 68}, {0, -3, 99}, {1, -3, 81}, {-1, -4, 25}, {0, -4, 41}, {1, -4, 25}},
	PropTreeRound:    {{-1, 0, 38}, {1, 0, 43}, {-1, -1, 98}, {0, -1, 100}, {1, -1, 99}, {-1, -2, 71}, {0, -2, 98}, {1, -2, 69}, {0, -3, 23}},
	PropTreeOak:      {{-1, 0, 21}, {1, 0, 13}, {-1, -1, 76}, {0, -1, 99}, {1, -1, 72}, {-1, -2, 56}, {0, -2, 77}, {1, -2, 52}},
	PropTreeSmall:    {{-1, 0, 29}, {1, 0, 11}, {-1, -1, 11}, {0, -1, 97}, {1, -1, 35}, {0, -2, 68}, {1, -2, 19}},
	PropTreeTall:     {{-1, -1, 46}, {0, -1, 81}, {1, -1, 45}, {-1, -2, 99}, {0, -2, 100}, {1, -2, 98}, {-1, -3, 46}, {0, -3, 74}, {1, -3, 46}},
	PropConifer:      {{-1, 0, 20}, {1, 0, 17}, {-1, -1, 45}, {0, -1, 100}, {1, -1, 33}, {-1, -2, 28}, {0, -2, 100}, {1, -2, 17}, {0, -3, 83}, {0, -4, 15}},
	PropConiferSlim:  {{-1, -1, 20}, {0, -1, 94}, {1, -1, 13}, {0, -2, 73}},
	PropCypress:      {{-1, -1, 59}, {0, -1, 84}, {1, -1, 59}, {-1, -2, 37}, {0, -2, 99}, {1, -2, 59}, {0, -3, 28}},
	PropBush:         {{-1, 0, 17}, {1, 0, 16}, {0, -1, 32}},
	PropBushSmall:    {{0, -1, 20}},
	PropSaguaro:      {{-1, -1, 45}, {0, -1, 95}, {1, -1, 39}, {-1, -2, 43}, {0, -2, 95}, {1, -2, 53}, {0, -3, 53}, {1, -3, 17}},
	PropSaguaro2:     {{-1, -1, 41}, {0, -1, 95}, {1, -1, 43}, {-1, -2, 40}, {0, -2, 95}, {1, -2, 56}, {0, -3, 53}, {1, -3, 17}},
	PropCactus:       {{-1, 0, 15}, {-1, -1, 12}, {0, -1, 79}, {0, -2, 30}},
	PropPricklyPear:  {{-1, 0, 10}, {1, 0, 10}, {0, -1, 32}},
	PropBoulder:      {{-1, 0, 39}, {1, 0, 33}, {0, -1, 14}},
	PropBoulder2:     {{-1, 0, 35}, {1, 0, 37}, {0, -1, 10}},
	PropRockPile:     {{-1, 0, 29}, {1, 0, 39}, {0, -1, 38}, {1, -1, 12}},
	PropRockRound:    {{-1, 0, 25}, {1, 0, 19}, {0, -1, 33}},
	PropRockBig:      {{-1, 0, 100}, {1, 0, 93}, {-1, -1, 32}, {0, -1, 85}, {1, -1, 97}, {0, -2, 20}, {1, -2, 28}},
	PropBoulderGray:  {{-1, 0, 39}, {1, 0, 34}, {0, -1, 14}},
	PropRockPileGray: {{-1, 0, 29}, {1, 0, 39}, {0, -1, 38}, {1, -1, 12}},
	PropCattails:     {{0, -1, 15}},
	PropCattails2:    {{0, -1, 17}},
	PropReeds:        {{0, -1, 11}},
	PropSignpost:     {{0, -1, 17}, {0, -2, 35}, {0, -3, 18}},
	PropBench:        {{1, 0, 58}},
	PropLamp:         {{0, -1, 44}},
	PropFountain:     {{1, 0, 88}, {0, -1, 43}, {1, -1, 38}},
	PropWell:         {{1, 0, 69}, {0, -1, 57}, {1, -1, 61}, {0, -2, 51}, {1, -2, 53}},
	PropStatue:       {{0, -1, 31}},
	PropTable:        {{1, 0, 73}},
	PropBarrels:      {{1, 0, 83}, {0, -1, 35}, {1, -1, 56}},
	PropCrates:       {{1, 0, 93}, {0, -1, 32}, {1, -1, 36}},
	PropSacks:        {{1, 0, 92}, {0, -1, 34}, {1, -1, 39}},
	PropUrns:         {{1, 0, 75}},
	PropHay:          {{1, 0, 53}},
	PropFirewood:     {{1, 0, 85}, {0, -1, 17}, {1, -1, 33}},
	PropStallOrange:  {{1, 0, 95}, {0, -1, 100}, {1, -1, 100}, {0, -2, 100}, {1, -2, 100}, {0, -3, 74}, {1, -3, 74}},
	PropStallGreen:   {{1, 0, 95}, {0, -1, 100}, {1, -1, 100}, {0, -2, 100}, {1, -2, 100}, {0, -3, 74}, {1, -3, 74}},
	PropStallBlue:    {{1, 0, 95}, {0, -1, 100}, {1, -1, 100}, {0, -2, 100}, {1, -2, 100}, {0, -3, 74}, {1, -3, 74}},
	PropBoat:         {{-1, 0, 75}, {1, 0, 81}, {0, -1, 12}},
	PropPotFlowers:   {{0, -1, 25}},
	PropPotFlowers2:  {{0, -1, 17}},
	// Snow-dusted copies of the bushes keep their footprints.
	PropBushSnow:      {{-1, 0, 17}, {1, 0, 16}, {0, -1, 32}},
	PropBushSmallSnow: {{0, -1, 20}},
}

// Flora is a theme's choice of props for each kind of solid tile.
type Flora struct {
	Trees, Edge, Rocks, Short []int
	Reeds                     bool // cattails grow along green water
	Frost                     bool // bushes wear snow
	// Authored decorations: the fountain (or well) piece, the containers stacked on Crate
	// tiles, the market stalls and the potted plants on Planter tiles.
	Fountain                int
	Crates, Stalls, Planter []int
}

// Floras are indexed by Map.Theme.
var Floras = []Flora{
	{Trees: []int{PropPalm, PropPalm2, PropPalmTall}, Edge: []int{PropTreeRound, PropPalm, PropTreeOak, PropPalmTall2, PropBush},
		Rocks: []int{PropBoulderGray}, Short: []int{PropBush, PropBushSmall},
		Fountain: PropFountain, Crates: []int{PropBarrels, PropCrates}, Stalls: []int{PropStallBlue, PropStallOrange}, Planter: []int{PropPotFlowers, PropPotFlowers2}},
	{Trees: []int{PropPalm, PropPalm2}, Edge: []int{PropPalm, PropPalmTall, PropBush, PropPalmTall2},
		Rocks: []int{PropBoulderGray}, Short: []int{PropBush, PropBushSmall},
		Fountain: PropFountain, Crates: []int{PropBarrels, PropCrates}, Stalls: []int{PropStallBlue}, Planter: []int{PropPotFlowers}},
	{Trees: []int{PropPalmTall, PropPalmTall2, PropPalm2}, Edge: []int{PropPalmTall2, PropPalm, PropPalmTall, PropBush},
		Rocks: []int{PropBoulderGray}, Short: []int{PropBush, PropBushSmall},
		Fountain: PropFountain, Crates: []int{PropCrates, PropBarrels, PropSacks}, Stalls: []int{PropStallBlue, PropStallOrange, PropStallGreen}, Planter: []int{PropPotFlowers, PropPotFlowers2}},
	{Trees: []int{PropCypress, PropTreeOak, PropBush}, Edge: []int{PropTreeTall, PropCypress, PropTreeRound, PropTreeOak},
		Rocks: []int{PropRockPileGray}, Short: []int{PropBush, PropBushSmall}, Reeds: true,
		Fountain: PropWell, Crates: []int{PropBarrels, PropSacks}, Stalls: []int{PropStallGreen}, Planter: []int{PropPotFlowers2}},
	{Trees: []int{PropTreeRound, PropCypress, PropPalm2, PropBush}, Edge: []int{PropTreeTall, PropTreeRound, PropCypress, PropConifer},
		Rocks: []int{PropRockPileGray}, Short: []int{PropBush, PropBushSmall}, Reeds: true,
		Fountain: PropFountain, Crates: []int{PropSacks, PropBarrels, PropHay}, Stalls: []int{PropStallGreen, PropStallOrange}, Planter: []int{PropPotFlowers2, PropPotFlowers}},
	{Trees: []int{PropConifer, PropConiferSlim, PropBoulder}, Edge: []int{PropRockBig, PropConifer, PropBoulder2, PropConiferSlim},
		Rocks: []int{PropBoulder, PropBoulder2, PropRockPile, PropRockRound}, Short: []int{PropBoulder, PropRockPile},
		Fountain: PropWell, Crates: []int{PropFirewood, PropBarrels}, Stalls: []int{PropStallOrange}, Planter: []int{PropPotFlowers2}},
	{Trees: []int{PropSaguaro, PropSaguaro2, PropCactus, PropPricklyPear}, Edge: []int{PropRockBig, PropBoulder2, PropSaguaro, PropRockPile},
		Rocks: []int{PropBoulder, PropBoulder2, PropRockPile, PropRockRound}, Short: []int{PropPricklyPear, PropBoulder2},
		Fountain: PropWell, Crates: []int{PropUrns, PropFirewood, PropBarrels}, Stalls: []int{PropStallOrange}, Planter: []int{PropPotFlowers2}},
	{Trees: []int{PropCypress, PropTreeTall, PropTreeRound}, Edge: []int{PropCypress, PropTreeTall, PropBush, PropTreeOak},
		Rocks: []int{PropBoulderGray}, Short: []int{PropBush, PropBushSmall},
		Fountain: PropFountain, Crates: []int{PropBarrels, PropCrates}, Stalls: []int{PropStallGreen, PropStallBlue}, Planter: []int{PropPotFlowers, PropPotFlowers2}},
	{Trees: []int{PropConifer, PropConiferSlim, PropConifer}, Edge: []int{PropConifer, PropRockBig, PropConiferSlim, PropBoulderGray},
		Rocks: []int{PropBoulderGray, PropRockPileGray, PropRockRound}, Short: []int{PropBushSmall, PropBush}, Frost: true,
		Fountain: PropWell, Crates: []int{PropFirewood, PropCrates}, Stalls: []int{PropStallBlue}, Planter: []int{PropPotFlowers2}},
	{Trees: []int{PropPalmTall, PropTreeOak, PropPalm2, PropPalmTall2}, Edge: []int{PropTreeOak, PropPalmTall, PropTreeRound, PropPalm, PropBush},
		Rocks: []int{PropBoulderGray, PropRockPileGray}, Short: []int{PropBushSmall},
		Fountain: PropFountain, Crates: []int{PropUrns, PropBarrels, PropCrates}, Stalls: []int{PropStallOrange, PropStallGreen}, Planter: []int{PropPotFlowers, PropPotFlowers2}},
	{Trees: []int{PropConifer, PropConiferSlim, PropTreeTall}, Edge: []int{PropConifer, PropBoulderGray, PropConiferSlim, PropConifer, PropTreeTall},
		Rocks: []int{PropBoulderGray, PropRockPileGray, PropRockRound}, Short: []int{PropBushSmall},
		Fountain: PropFountain, Crates: []int{PropFirewood, PropHay, PropBarrels}, Stalls: []int{PropStallBlue, PropStallGreen}, Planter: []int{PropPotFlowers}},
}

// Vary gives stable per-tile variation, so decorations never move between loads.
func Vary(id, x, y, salt int) int {
	h := uint32(id*0x27d4eb2d ^ x*0x165667b1 ^ y*0x61c88647 ^ salt*0x2545f491)
	h ^= h >> 15
	h *= 0x2c1b3c6d
	h ^= h >> 12
	h *= 0x297a2d39
	h ^= h >> 15
	return int(h & 0x7fffffff)
}

// EdgeJitter is the horizontal pixel offset of the prop on a map-edge tile.
func EdgeJitter(id, x, y int) int { return Vary(id, x, y, 11)%9 - 4 }

// Town reports whether m is a town, drawn with streets and buildings: an outdoor map with
// buildings on it. Its clinic and shop are rooms of their own (rooms.go).
func (m Map) Town() bool {
	return m.Outdoors() && slices.Contains(m.Tiles, Roof)
}

// Outdoors reports whether m is drawn as open country rather than a room.
func (m Map) Outdoors() bool { return m.Region != nil }

// Prop returns the scenery prop standing on (x, y) of map id, or NoProp. Tall art whose
// footprint would hide a street, sidewalk, doorway or map exit is swapped for a low plant or rock.
// Indoors only authored decorations stand, such as a clinic's potted plants.
func (m Map) Prop(id, x, y int) int {
	if m.Theme < 0 || m.Theme >= len(Floras) {
		return NoProp
	}
	fl := Floras[m.Theme]
	if !m.Outdoors() {
		if p, ok := m.decor(id, x, y, fl); ok {
			return p
		}
		return NoProp
	}
	p := m.prop(id, x, y, fl)
	if fl.Frost {
		switch p {
		case PropBush:
			return PropBushSnow
		case PropBushSmall:
			return PropBushSmallSnow
		}
	}
	return p
}

func (m Map) prop(id, x, y int, fl Flora) int {
	if p, ok := m.decor(id, x, y, fl); ok {
		return p
	}
	short := false
	for dy := 1; dy <= 3; dy++ {
		for dx := -1; dx <= 1; dx++ {
			switch m.Tile(x+dx, y-dy) {
			case Road, RoadLower, Door:
				short = true
			}
		}
	}
	pick := func(list []int, salt int) int {
		p := list[Vary(id, x, y, salt)%len(list)]
		for _, d := range Footprints[p] {
			if m.keepClear(x+d.DX, y+d.DY) && (d.DY < 0 && d.Pct >= Hidden/2 || d.Pct >= Hidden) {
				short = true
			}
		}
		if short {
			return fl.Short[Vary(id, x, y, salt)%len(fl.Short)]
		}
		return p
	}
	switch m.Tile(x, y) {
	case Palm, Pine:
		return pick(fl.Trees, 1)
	case Fence:
		return PropBushSmall
	case SignTile:
		return PropSignpost
	case Stone:
		if m.Doorway(x, y) {
			return NoProp
		}
		return fl.Rocks[Vary(id, x, y, 4)%len(fl.Rocks)]
	case Edge:
		// Leave the sea open, including under piers that run out to the border.
		ix, iy := min(max(x, 1), m.W-2), min(max(y, 1), m.H-2)
		for m.Tile(ix, iy) == Deck && m.Tile(ix-1, iy) == Deck {
			ix--
		}
		if in := m.Tile(ix, iy); in == Surf || in == Boat || in == Deck && m.Tile(ix-1, iy) == Surf {
			return NoProp
		}
		// Border trees never overhang an authored path, plaza or boardwalk.
		for _, d := range Footprints[fl.Edge[Vary(id, x, y, 5)%len(fl.Edge)]] {
			switch m.Tile(x+d.DX, y+d.DY) {
			case Path, Plaza, Deck:
				if d.DY < 0 && d.Pct >= Hidden/2 {
					short = true
				}
			}
		}
		return pick(fl.Edge, 5)
	case Surf:
		shore := m.Tile(x, y-1) != Surf || m.Tile(x, y+1) != Surf || m.Tile(x-1, y) != Surf || m.Tile(x+1, y) != Surf
		if h := Vary(id, x, y, 11) % 100; fl.Reeds && shore && h >= 18 && h < 40 {
			return PropCattails + h%3
		}
	}
	return NoProp
}

// Decoration reports whether tile kind t is an authored decoration: solid, and drawn on the
// paving, boardwalk or path around it.
func Decoration(t int) bool { return t >= Bench && t <= Hedge && t != Boat }

// DecorSpan is how many tiles wide each authored decoration is. A row of a decoration's
// glyph holds one piece per span, counted from the left end of the run, and blocks two rows
// tall (fountains and stalls) are drawn once from their bottom row. Wider art is anchored on
// the run's middle tile, or the left of the two middle tiles, and package scenery draws
// props on their anchor.
var DecorSpan = map[int]int{Bench: 2, Fountain: 2, Crate: 2, Table: 2, Stall: 2, Boat: 3}

// DecorTall lists the decorations whose glyph block is two rows tall.
var DecorTall = map[int]bool{Fountain: true, Stall: true}

// decor picks the authored decoration drawn on (x, y), if the tile anchors one.
func (m Map) decor(id, x, y int, fl Flora) (int, bool) {
	t := m.Tile(x, y)
	var pool []int
	switch t {
	case Bench:
		pool = []int{PropBench}
	case Lamp:
		pool = []int{PropLamp}
	case Fountain:
		pool = []int{fl.Fountain}
	case Crate:
		pool = fl.Crates
	case Stall:
		pool = fl.Stalls
	case Statue:
		pool = []int{PropStatue}
	case Table:
		pool = []int{PropTable}
	case Boat:
		pool = []int{PropBoat}
	case Planter:
		pool = fl.Planter
	default:
		return NoProp, false
	}
	if DecorTall[t] && m.Tile(x, y+1) == t {
		return NoProp, true
	}
	span, start := max(1, DecorSpan[t]), x
	for m.Tile(start-1, y) == t {
		start--
	}
	if (x-start)%span != (span-1)/2 {
		return NoProp, true
	}
	return pool[Vary(id, x, y, 13)%len(pool)], true
}

// keepClear reports whether (x, y) is a street, sidewalk, doorway or map exit, which tall art
// must leave in plain view.
func (m Map) keepClear(x, y int) bool {
	switch t := m.Tile(x, y); t {
	case Road, RoadLower, Walk, Door:
		return true
	default:
		return walkable(t) && (x == 0 || y == 0 || x == m.W-1 || y == m.H-1)
	}
}

// Doorway reports whether (x, y) is the rock between an outdoor door tile and the wall above
// it, which is paved so the path visibly leads to the building's drawn door.
func (m Map) Doorway(x, y int) bool {
	return m.Tile(x, y) == Stone && m.Tile(x, y+1) == Door && m.Tile(x, y-1) == Wall
}

// Hidden is the share of a character's body, in percent, that art may cover before it counts:
// art on a prop's own row that spreads over most of a neighbouring tile is part of the prop's
// ground footprint, and tall art is kept from hiding most of a street, doorway or exit.
const Hidden = 50

// footprint marks the otherwise walkable tiles that a prop's base stands on. Collision follows
// the ground a prop occupies, not its visual extent: the prop's own tile is solid by its tile
// kind, and art on its row that spreads over most of a neighbouring tile, such as a big rock's
// flanks, widens its base. Canopies, roofs and other art drawn above the base only overhang
// the tiles behind it, which stay walkable; depth sorting draws that art over a character
// standing there. Passable treats footprint tiles as blocked.
func (m Map) footprint(id int) []bool {
	out := make([]bool, len(m.Tiles))
	for y := range m.H {
		for x := range m.W {
			p := m.Prop(id, x, y)
			if p == NoProp {
				continue
			}
			for _, d := range Footprints[p] {
				if tx, ty := x+d.DX, y+d.DY; d.DY == 0 && d.Pct >= Hidden && walkable(m.Tile(tx, ty)) {
					out[ty*m.W+tx] = true
				}
			}
		}
	}
	return out
}

// Overhang returns, for every tile of map id, the share of a character's body (in percent,
// summed over overlapping art and capped at 100) that scenery drawn in front of the tile hides:
// tree canopies, tall props and building roofs rising above their bases. It never affects
// collision; the ?collision overlay and the tests use it to show where riders walk behind art.
func (m Map) Overhang(id int) []int {
	above := make([]int, len(m.Tiles))
	in := func(x, y int) bool { return x >= 0 && y >= 0 && x < m.W && y < m.H }
	for y := range m.H {
		for x := range m.W {
			p := m.Prop(id, x, y)
			if p == NoProp {
				continue
			}
			for _, d := range Footprints[p] {
				if tx, ty := x+d.DX, y+d.DY; d.DY < 0 && in(tx, ty) {
					above[ty*m.W+tx] += d.Pct
				}
			}
		}
	}
	for _, b := range m.Buildings(id) {
		for k := 1; k <= BuildingRise && b.Y-k >= 0; k++ {
			for x := b.X; x < b.X+b.W; x++ {
				above[(b.Y-k)*m.W+x] += b.shade(k, x-b.X)
			}
		}
	}
	for i := range above {
		above[i] = min(above[i], 100)
	}
	return above
}
