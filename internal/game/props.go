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
}

// Flora is a theme's choice of props for each kind of solid tile.
type Flora struct {
	Trees, Edge, Rocks, Short []int
	Reeds                     bool // cattails grow along green water
}

// Floras are indexed by Map.Theme.
var Floras = []Flora{
	{Trees: []int{PropPalm, PropPalm2, PropPalmTall}, Edge: []int{PropTreeRound, PropPalm, PropTreeOak, PropPalmTall2, PropBush},
		Rocks: []int{PropBoulderGray}, Short: []int{PropBush, PropBushSmall}},
	{Trees: []int{PropPalm, PropPalm2}, Edge: []int{PropPalm, PropPalmTall, PropBush, PropPalmTall2},
		Rocks: []int{PropBoulderGray}, Short: []int{PropBush, PropBushSmall}},
	{Trees: []int{PropPalmTall, PropPalmTall2, PropPalm2}, Edge: []int{PropPalmTall2, PropPalm, PropPalmTall, PropBush},
		Rocks: []int{PropBoulderGray}, Short: []int{PropBush, PropBushSmall}},
	{Trees: []int{PropCypress, PropTreeOak, PropBush}, Edge: []int{PropTreeTall, PropCypress, PropTreeRound, PropTreeOak},
		Rocks: []int{PropRockPileGray}, Short: []int{PropBush, PropBushSmall}, Reeds: true},
	{Trees: []int{PropTreeRound, PropCypress, PropPalm2, PropBush}, Edge: []int{PropTreeTall, PropTreeRound, PropCypress, PropConifer},
		Rocks: []int{PropRockPileGray}, Short: []int{PropBush, PropBushSmall}, Reeds: true},
	{Trees: []int{PropConifer, PropConiferSlim, PropBoulder}, Edge: []int{PropRockBig, PropConifer, PropBoulder2, PropConiferSlim},
		Rocks: []int{PropBoulder, PropBoulder2, PropRockPile, PropRockRound}, Short: []int{PropBoulder, PropRockPile}},
	{Trees: []int{PropSaguaro, PropSaguaro2, PropCactus, PropPricklyPear}, Edge: []int{PropRockBig, PropBoulder2, PropSaguaro, PropRockPile},
		Rocks: []int{PropBoulder, PropBoulder2, PropRockPile, PropRockRound}, Short: []int{PropPricklyPear, PropBoulder2}},
	{Trees: []int{PropCypress, PropTreeTall, PropTreeRound}, Edge: []int{PropCypress, PropTreeTall, PropBush, PropTreeOak},
		Rocks: []int{PropBoulderGray}, Short: []int{PropBush, PropBushSmall}},
	{Trees: []int{PropConifer, PropConiferSlim, PropConifer}, Edge: []int{PropConifer, PropRockBig, PropConiferSlim, PropBoulderGray},
		Rocks: []int{PropBoulderGray, PropRockPileGray, PropRockRound}, Short: []int{PropBoulderGray, PropRockPileGray}},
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

// Town reports whether m is a town, drawn with streets and buildings.
func (m Map) Town() bool {
	return slices.ContainsFunc(m.NPCs, func(n NPC) bool { return n.Role == "heal" })
}

// Outdoors reports whether m is drawn as open country rather than a room.
func (m Map) Outdoors() bool { return m.Region != nil }

// Prop returns the scenery prop standing on (x, y) of map id, or NoProp. Tall art whose
// footprint would hide a street, sidewalk, doorway or map exit is swapped for a low plant or rock.
func (m Map) Prop(id, x, y int) int {
	if !m.Outdoors() || m.Theme < 0 || m.Theme >= len(Floras) {
		return NoProp
	}
	fl := Floras[m.Theme]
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
		if m.Tile(min(max(x, 1), m.W-2), min(max(y, 1), m.H-2)) == Surf {
			return NoProp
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

// Building is a town building's Roof/Wall/Door footprint in tiles.
type Building struct{ X, Y, W, H int }

// Building art is 5x7 tiles, centered on the footprint with its base on the footprint's
// bottom row.
const BuildingArtW, BuildingArtH = 5, 7

// roofShades is the percentage of a character's body that building art hides in each art
// column, for rows 5, 6 and 7 above the art's base, measured from the town sheets. Lower
// rows are fully hidden.
var roofShades = [...][BuildingArtW]int{
	{100, 100, 100, 100, 100},
	{81, 100, 100, 100, 76},
	{18, 69, 69, 69, 16},
}

// Buildings lists the footprints drawn as buildings; only towns draw them.
func (m Map) Buildings() []Building {
	if !m.Town() {
		return nil
	}
	var out []Building
	for y := range m.H {
		for x := range m.W {
			if m.Tile(x, y) != Roof || m.Tile(x-1, y) == Roof || m.Tile(x, y-1) == Roof {
				continue
			}
			b := Building{X: x, Y: y}
			for m.Tile(x+b.W, y) == Roof {
				b.W++
			}
			for t := m.Tile(x, y+b.H); t == Roof || t == Wall || t == Door; t = m.Tile(x, y+b.H) {
				b.H++
			}
			out = append(out, b)
		}
	}
	return out
}

// Hidden is the share of a character's body, in percent, that scenery may cover before the
// tile counts as occupied by that scenery.
const Hidden = 50

// covered marks the tiles where foreground scenery would hide a character, or where solid art
// spills off its own tile far enough that walking there would look like walking through it.
// Passable treats them as blocked.
func (m Map) covered(id int) []bool {
	const tile = 32
	out := make([]bool, len(m.Tiles))
	above := make([]int, len(m.Tiles))
	in := func(x, y int) bool { return x >= 0 && y >= 0 && x < m.W && y < m.H }
	for y := range m.H {
		for x := range m.W {
			p := m.Prop(id, x, y)
			if p == NoProp {
				continue
			}
			for _, d := range Footprints[p] {
				switch tx, ty := x+d.DX, y+d.DY; {
				case !in(tx, ty):
				case d.DY < 0:
					// Shades from several props drawn over the same tile add up.
					above[ty*m.W+tx] += d.Pct
				case d.Pct >= Hidden:
					out[ty*m.W+tx] = true
				}
			}
		}
	}
	for _, b := range m.Buildings() {
		left, base := b.X*tile+(b.W-BuildingArtW)*tile/2, b.Y+b.H
		for y := max(0, base-BuildingArtH); y < b.Y; y++ {
			shades := [BuildingArtW]int{100, 100, 100, 100, 100}
			if up := base - y; up >= 5 {
				shades = roofShades[up-5]
			}
			for x := range m.W {
				pct := 0
				for c, shade := range shades {
					lo := left + c*tile
					pct += shade * max(0, min(x*tile+tile, lo+tile)-max(x*tile, lo)) / tile
				}
				above[y*m.W+x] += pct
			}
		}
	}
	for i, pct := range above {
		out[i] = out[i] || pct >= Hidden
	}
	return out
}
