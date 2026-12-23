// Package scenery turns gameplay maps into layered artwork: painted ground, animated water and
// depth-sorted objects. It only decorates tiles; collision, encounters and coordinates stay in
// package game.
package scenery

import (
	"fmt"
	"image"
	"math"
	"slices"

	"lowtide/internal/game"
)

// Tile is the artwork size of one logical map tile.
const Tile = 32

// Sheets served from /assets.
const (
	TerrainSheet = "terrain.png"
	GroundSheet  = "ground.png"
	AerieSheet   = "aerie.png"
	DecalSheet   = "decals.png"
	PropSheet    = "props.png"
	WaterSheet   = "water.png"
)

// Terrain rows in terrain.png, matching tools/assetgen/lpc.py.
const (
	Grass = iota
	GrassLight
	GrassDark
	GrassDead
	Sand
	Water
	WaterGreen
	DirtTan
	EarthCracked
	StoneTan
	DirtBrown
	Snow
)

// Lower terrains are painted first; higher ones overlap their edges.
var rank = [...]int{Water: 0, WaterGreen: 1, Sand: 2, EarthCracked: 3, DirtTan: 4, DirtBrown: 5, StoneTan: 6,
	GrassDead: 7, GrassLight: 8, Snow: 8, Grass: 9, GrassDark: 10}

// Props in props.png, matching tools/assetgen/lpc.py.
const (
	Palm = iota
	Palm2
	PalmTall
	PalmTall2
	TreeRound
	TreeOak
	TreeSmall
	TreeTall
	Conifer
	ConiferSlim
	Cypress
	Bush
	BushSmall
	Saguaro
	Saguaro2
	Cactus
	PricklyPear
	Boulder
	Boulder2
	RockPile
	RockRound
	RockBig
	BoulderGray
	RockPileGray
	Cattails
	Cattails2
	Reeds
	TallGrass
	TallGrass2
	Signpost
)

const (
	propW, propH, propCols = 128, 176, 8
	buildingW, buildingH   = 5 * Tile, 7 * Tile
)

// Pieces in ground.png and decals.png.
const (
	gAsphalt, gLane, gWalk, gMat, gFloor, gWall, gTrim, gRug = 0, 1, 2, 18, 66, 69, 72, 86
	gArrow                                                   = 87 // by game side: south, west, east, north
	mounds, lilies, shells, pebbles                          = 9, 11, 14, 16
)

// Sprite is one piece of artwork placed in world pixels.
type Sprite struct {
	Sheet  string
	Src    image.Rectangle
	X, Y   int
	Depth  int // the world row of its base, for ordering objects and characters
	Frames int // animated sprites step through Frames tiles to the right of Src
}

// Scene is a map's artwork. Ground is painted once; Water and Objects are drawn every frame.
type Scene struct {
	W, H    int
	Ground  []Sprite
	Water   []Sprite
	Objects []Sprite
}

type theme struct {
	lawn, alt, brush, path, sand, water, stone int
	trees, edge, rocks, short                  []int
	flowers                                    []int
}

var themes = []theme{
	{lawn: Grass, alt: GrassLight, brush: GrassDark, path: DirtTan, sand: Sand, water: Water, stone: EarthCracked,
		trees: []int{Palm, Palm2, PalmTall}, edge: []int{TreeRound, Palm, TreeOak, PalmTall2, Bush}, rocks: []int{BoulderGray}, short: []int{Bush, BushSmall},
		flowers: []int{0, 1, 2, 3, 6, 7}},
	{lawn: GrassLight, alt: Sand, brush: Grass, path: Sand, sand: Sand, water: Water, stone: EarthCracked,
		trees: []int{Palm, Palm2}, edge: []int{Palm, PalmTall, Bush, PalmTall2}, rocks: []int{BoulderGray}, short: []int{Bush, BushSmall},
		flowers: []int{4, 1, 9, 10}},
	{lawn: Grass, alt: Sand, brush: GrassDark, path: DirtTan, sand: Sand, water: Water, stone: EarthCracked,
		trees: []int{PalmTall, PalmTall2, Palm2}, edge: []int{PalmTall2, Palm, PalmTall, Bush}, rocks: []int{BoulderGray}, short: []int{Bush, BushSmall},
		flowers: []int{2, 5, 8, 0}},
	{lawn: GrassDark, alt: Grass, brush: GrassDark, path: DirtBrown, sand: Sand, water: WaterGreen, stone: EarthCracked,
		trees: []int{Cypress, TreeOak, Bush}, edge: []int{TreeTall, Cypress, TreeRound, TreeOak}, rocks: []int{RockPileGray}, short: []int{Bush, BushSmall},
		flowers: []int{5, 3, 9, 10}},
	{lawn: Grass, alt: GrassDark, brush: GrassDark, path: DirtBrown, sand: Sand, water: WaterGreen, stone: EarthCracked,
		trees: []int{TreeRound, Cypress, Palm2, Bush}, edge: []int{TreeTall, TreeRound, Cypress, Conifer}, rocks: []int{RockPileGray}, short: []int{Bush, BushSmall},
		flowers: []int{6, 7, 8, 2, 0, 3}},
	{lawn: GrassDead, alt: DirtTan, brush: GrassDead, path: DirtTan, sand: Sand, water: Water, stone: EarthCracked,
		trees: []int{Conifer, ConiferSlim, Boulder}, edge: []int{RockBig, Conifer, Boulder2, ConiferSlim}, rocks: []int{Boulder, Boulder2, RockPile, RockRound}, short: []int{Boulder, RockPile},
		flowers: []int{4, 9}},
	{lawn: DirtTan, alt: GrassDead, brush: GrassDead, path: EarthCracked, sand: Sand, water: Water, stone: EarthCracked,
		trees: []int{Saguaro, Saguaro2, Cactus, PricklyPear}, edge: []int{RockBig, Boulder2, Saguaro, RockPile}, rocks: []int{Boulder, Boulder2, RockPile, RockRound}, short: []int{PricklyPear, Boulder2},
		flowers: []int{4, 2}},
	{lawn: GrassLight, alt: Grass, brush: GrassDark, path: DirtTan, sand: Sand, water: Water, stone: StoneTan,
		trees: []int{Cypress, TreeTall, TreeRound}, edge: []int{Cypress, TreeTall, Bush, TreeOak}, rocks: []int{BoulderGray}, short: []int{Bush, BushSmall},
		flowers: []int{4, 1, 6, 9}},
	{lawn: Snow, alt: Snow, brush: Snow, path: StoneTan, sand: Snow, water: Water, stone: StoneTan,
		trees: []int{Conifer, ConiferSlim, Conifer}, edge: []int{Conifer, RockBig, ConiferSlim, BoulderGray}, rocks: []int{BoulderGray, RockPileGray, RockRound}, short: []int{BoulderGray, RockPileGray},
		flowers: []int{4, 9}},
}

// hash gives stable per-tile variation, so decorations never move between loads.
func hash(id, x, y, salt int) int {
	h := uint32(id*0x27d4eb2d ^ x*0x165667b1 ^ y*0x61c88647 ^ salt*0x2545f491)
	h ^= h >> 15
	h *= 0x2c1b3c6d
	h ^= h >> 12
	h *= 0x297a2d39
	h ^= h >> 15
	return int(h & 0x7fffffff)
}

func pick(list []int, id, x, y, salt int) int { return list[hash(id, x, y, salt)%len(list)] }

// patch is smooth value noise in [0, 1) for organic terrain patches.
func patch(id, x, y int) float64 {
	const cell = 4
	gx, gy := float64(x)/cell, float64(y)/cell
	x0, y0 := int(math.Floor(gx)), int(math.Floor(gy))
	fx, fy := gx-float64(x0), gy-float64(y0)
	v := func(i, j int) float64 { return float64(hash(id, i, j, 7)%1000) / 1000 }
	top := v(x0, y0)*(1-fx) + v(x0+1, y0)*fx
	bottom := v(x0, y0+1)*(1-fx) + v(x0+1, y0+1)*fx
	return top*(1-fy) + bottom*fy
}

func town(m game.Map) bool {
	return slices.ContainsFunc(m.NPCs, func(n game.NPC) bool { return n.Role == "heal" })
}

func clamp(v, lo, hi int) int { return max(lo, min(hi, v)) }

func propRect(i int) image.Rectangle {
	return image.Rect(i%propCols*propW, i/propCols*propH, i%propCols*propW+propW, i/propCols*propH+propH)
}

// prop places a prop's foot at (fx, fy) in world pixels.
func prop(i, fx, fy, depth int) Sprite {
	return Sprite{Sheet: PropSheet, Src: propRect(i), X: fx - propW/2, Y: fy - propH + 8, Depth: depth}
}

func piece(sheet string, i, x, y int) Sprite {
	return Sprite{Sheet: sheet, Src: image.Rect(i%16*Tile, i/16*Tile, i%16*Tile+Tile, i/16*Tile+Tile), X: x, Y: y}
}

func decal(i, x, y int) Sprite {
	return Sprite{Sheet: DecalSheet, Src: image.Rect(i*Tile, 0, i*Tile+Tile, Tile), X: x, Y: y}
}

// Build lays out the artwork for map id.
func Build(id int, m game.Map) Scene {
	s := Scene{W: m.W * Tile, H: m.H * Tile}
	if m.Region == nil {
		s.interior(id, m)
		return s
	}
	th := themes[clamp(m.Theme, 0, len(themes)-1)]
	urban := town(m)
	terrain := make([]int, m.W*m.H)
	at := func(x, y int) int { return terrain[clamp(y, 0, m.H-1)*m.W+clamp(x, 0, m.W-1)] }
	for y := range m.H {
		for x := range m.W {
			t := m.Tile(x, y)
			if t == game.Edge {
				t = m.Tile(clamp(x, 1, m.W-2), clamp(y, 1, m.H-2))
			}
			v := th.lawn
			switch t {
			case game.Brush:
				v = th.brush
			case game.Sand:
				v = th.sand
			case game.SignTile:
				// A signpost stands on the beach when there is sand beside it.
				for dir := range game.DX {
					if m.Tile(x+game.DX[dir], y+game.DY[dir]) == game.Sand {
						v = th.sand
					}
				}
			case game.Surf:
				v = th.water
			case game.Stone:
				v = th.stone
			case game.Road, game.RoadLower, game.Walk:
				if !urban {
					v = th.path
				} else if patch(id, x, y) > .6 {
					v = th.alt
				}
			default:
				if patch(id, x, y) > .6 {
					v = th.alt
				}
			}
			terrain[y*m.W+x] = v
		}
	}
	s.paint(id, m.W, m.H, at)
	s.overlay(id, m, urban)
	s.decorate(id, m, th, urban, at)
	return s
}

// paint lays terrain layers from lowest to highest rank on a grid offset by half a tile, so
// each transition sits on the boundary between two logical tiles.
func (s *Scene) paint(id, w, h int, at func(x, y int) int) {
	var present []int
	for y := range h {
		for x := range w {
			if t := at(x, y); !slices.Contains(present, t) {
				present = append(present, t)
			}
		}
	}
	slices.SortFunc(present, func(a, b int) int { return rank[a] - rank[b] })
	src := func(t, col int) image.Rectangle { return image.Rect(col*Tile, t*Tile, col*Tile+Tile, t*Tile+Tile) }
	variant := func(x, y int) int {
		if v := hash(id, x, y, 3) % 10; v >= 7 {
			return 17 + v%3
		}
		return 16
	}
	base := present[0]
	for y := range h {
		for x := range w {
			s.Ground = append(s.Ground, Sprite{Sheet: TerrainSheet, Src: src(base, variant(x, y)), X: x * Tile, Y: y * Tile})
		}
	}
	for _, t := range present[1:] {
		for j := 0; j <= h; j++ {
			for i := 0; i <= w; i++ {
				mask := 0
				for bit, c := range [4][2]int{{i - 1, j - 1}, {i, j - 1}, {i - 1, j}, {i, j}} {
					if rank[at(c[0], c[1])] >= rank[t] {
						mask |= 1 << bit
					}
				}
				col := mask
				if mask == 15 {
					col = variant(i, j)
				}
				if mask != 0 {
					s.Ground = append(s.Ground, Sprite{Sheet: TerrainSheet, Src: src(t, col), X: i*Tile - Tile/2, Y: j*Tile - Tile/2})
				}
			}
		}
	}
	for y := range h {
		for x := range w {
			t := at(x, y)
			if t != Water && t != WaterGreen {
				continue
			}
			open := true
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					open = open && at(x+dx, y+dy) == t
				}
			}
			if open {
				row := 0
				if t == WaterGreen {
					row = 1
				}
				s.Water = append(s.Water, Sprite{Sheet: WaterSheet, Src: image.Rect(0, row*Tile, Tile, row*Tile+Tile),
					X: x * Tile, Y: y * Tile, Frames: 4})
			}
		}
	}
}

// overlay paints streets and sidewalks over the terrain in towns. Where a side street meets
// the main street, its asphalt runs straight through the sidewalk, which stops at a curb on
// either side, and the center line breaks for the crossing. Exits off the map edge get an
// arrow painted on the last road tile.
func (s *Scene) overlay(id int, m game.Map, urban bool) {
	if !urban {
		return
	}
	// A sign set into the sidewalk is paved around; one on the lawn stands on grass.
	walk := func(x, y int) bool {
		t := m.Tile(x, y)
		return t == game.Walk || t == game.SignTile && (m.Tile(x-1, y) == game.Walk || m.Tile(x+1, y) == game.Walk)
	}
	road := func(x, y int) bool { t := m.Tile(x, y); return t == game.Road || t == game.RoadLower }
	for y := range m.H {
		for x := range m.W {
			px, py := x*Tile, y*Tile
			switch t := m.Tile(x, y); {
			case road(x, y):
				s.Ground = append(s.Ground, piece(GroundSheet, gAsphalt, px, py))
				if t == game.RoadLower && m.Tile(x, y-1) == game.Road && x%2 == 0 && !crossing(m, x, y) && !crossing(m, x+1, y) {
					s.Ground = append(s.Ground, piece(GroundSheet, gLane, px, py-Tile/2), piece(GroundSheet, gLane, px+Tile, py-Tile/2))
				}
			case walk(x, y):
				mask := 0
				for bit, d := range [4][2]int{{0, -1}, {1, 0}, {0, 1}, {-1, 0}} {
					if walk(x+d[0], y+d[1]) {
						mask |= 1 << bit
					}
				}
				// The curb's rounded edge shows the street beneath, not the lawn.
				if road(x, y-1) || road(x+1, y) || road(x, y+1) || road(x-1, y) {
					s.Ground = append(s.Ground, piece(GroundSheet, gAsphalt, px, py))
				}
				s.Ground = append(s.Ground, piece(GroundSheet, gWalk+mask, px, py))
			case t == game.Door || doorway(m, x, y):
				s.Ground = append(s.Ground, piece(GroundSheet, gWalk+5, px, py))
			}
		}
	}
	for _, e := range m.Exits {
		if side := edgeSide(m, e.X, e.Y); side >= 0 && road(e.X, e.Y) && road(e.X-game.DX[side], e.Y-game.DY[side]) {
			s.Ground = append(s.Ground, piece(GroundSheet, gArrow+side, (e.X-game.DX[side])*Tile, (e.Y-game.DY[side])*Tile))
		}
	}
}

// doorway reports whether (x, y) is the rock between an outdoor door tile and the wall above
// it, which is paved so the path visibly leads to the building's drawn door. Stepping onto
// the door tile below already goes inside, so the paving can never be walked on.
func doorway(m game.Map, x, y int) bool {
	return m.Tile(x, y) == game.Stone && m.Tile(x, y+1) == game.Door && m.Tile(x, y-1) == game.Wall
}

// crossing reports whether (x, y), on the lower lane of a two-lane street, lies where a side
// street meets it from the north or south.
func crossing(m game.Map, x, y int) bool {
	road := func(x, y int) bool { t := m.Tile(x, y); return t == game.Road || t == game.RoadLower }
	return m.Tile(x, y) == game.RoadLower && m.Tile(x, y-1) == game.Road && (road(x, y-2) || road(x, y+1))
}

// edgeSide returns the side of the map whose border holds (x, y), or -1 inside the map.
func edgeSide(m game.Map, x, y int) int {
	switch {
	case y == 0:
		return game.North
	case y == m.H-1:
		return game.South
	case x == 0:
		return game.West
	case x == m.W-1:
		return game.East
	}
	return -1
}

func (s *Scene) decorate(id int, m game.Map, th theme, urban bool, at func(x, y int) int) {
	for y := range m.H {
		for x := range m.W {
			px, py := x*Tile, y*Tile
			foot, depth := py+Tile-4, py+Tile
			h := hash(id, x, y, 11)
			t := m.Tile(x, y)
			// Tall artwork below a road or doorway would hide it, so those spots get low plants.
			tall := func(list []int) []int {
				for dy := 1; dy <= 3; dy++ {
					for dx := -1; dx <= 1; dx++ {
						switch m.Tile(x+dx, y-dy) {
						case game.Road, game.RoadLower, game.Door:
							return th.short
						}
					}
				}
				return list
			}
			switch t {
			case game.Palm, game.Pine:
				s.Objects = append(s.Objects, prop(pick(tall(th.trees), id, x, y, 1), px+Tile/2, foot, depth))
			case game.Flower:
				s.Ground = append(s.Ground, decal(pick(th.flowers, id, x, y, 2), px, py))
			case game.Brush:
				s.Objects = append(s.Objects, prop(TallGrass+h%2, px+Tile/2, py+Tile+8, depth+1))
			case game.Fence:
				s.Objects = append(s.Objects, prop(BushSmall, px+Tile/2, foot, depth))
			case game.SignTile:
				s.Objects = append(s.Objects, prop(Signpost, px+Tile/2, foot, depth))
			case game.Stone:
				if doorway(m, x, y) {
					continue
				}
				s.Objects = append(s.Objects, prop(pick(th.rocks, id, x, y, 4), px+Tile/2, foot, depth))
			case game.Edge:
				if terrain := at(x, y); terrain == Water || terrain == WaterGreen {
					continue
				}
				s.Objects = append(s.Objects, prop(pick(tall(th.edge), id, x, y, 5), px+Tile/2+h%9-4, foot, depth))
			case game.Lawn:
				if h%100 < 5 {
					s.Ground = append(s.Ground, decal(pick(th.flowers, id, x, y, 6), px, py))
				} else if h%100 < 9 && !urban {
					s.Ground = append(s.Ground, decal(mounds+h%2, px, py))
				} else if h%100 < 13 && at(x, y) == GrassDead {
					s.Ground = append(s.Ground, decal(pebbles+h%4, px, py))
				}
			case game.Sand:
				if h%100 < 6 {
					s.Ground = append(s.Ground, decal(shells+h%2, px, py))
				}
			case game.Surf:
				if at(x, y) == WaterGreen {
					if h%100 < 18 {
						s.Ground = append(s.Ground, decal(lilies+h%3, px, py))
					} else if h%100 < 40 && (m.Tile(x, y-1) != game.Surf || m.Tile(x, y+1) != game.Surf || m.Tile(x-1, y) != game.Surf || m.Tile(x+1, y) != game.Surf) {
						s.Objects = append(s.Objects, prop(Cattails+h%3, px+Tile/2, foot, depth))
					}
				}
			}
		}
	}
	if urban {
		s.buildings(id, m)
	}
}

// buildings replaces each Roof/Wall footprint with a drawn building. Its sprite rises above
// the footprint so characters can pass behind the roof.
func (s *Scene) buildings(id int, m game.Map) {
	for y := range m.H {
		for x := range m.W {
			if m.Tile(x, y) != game.Roof || m.Tile(x-1, y) == game.Roof || m.Tile(x, y-1) == game.Roof {
				continue
			}
			w, h := 0, 0
			for m.Tile(x+w, y) == game.Roof {
				w++
			}
			for t := m.Tile(x, y+h); t == game.Roof || t == game.Wall || t == game.Door; t = m.Tile(x, y+h) {
				h++
			}
			kind := 2
			for _, n := range m.NPCs {
				if n.X >= x && n.X < x+w && n.Y == y+h {
					switch n.Role {
					case "heal":
						kind = 0
					case "shop":
						kind = 1
					}
				}
			}
			bottom := (y + h) * Tile
			s.Objects = append(s.Objects, Sprite{Sheet: fmt.Sprintf("town-%d.png", id),
				Src: image.Rect(kind*buildingW, 0, kind*buildingW+buildingW, buildingH),
				X:   x*Tile + (w*Tile-buildingW)/2, Y: bottom - buildingH, Depth: bottom})
		}
	}
}

// interior lays out a gym: a wooden floor, carpeted training mats and trimmed walls.
func (s *Scene) interior(id int, m game.Map) {
	mats := map[int]int{game.WaterMat: 0, game.GrassMat: 1, game.FireMat: 2}
	k := 0
	for _, t := range m.Tiles {
		if v, ok := mats[t]; ok {
			k = v
		}
	}
	room := func(x, y int) bool { return m.Tile(x, y) != game.Edge }
	for y := range m.H {
		for x := range m.W {
			px, py := x*Tile, y*Tile
			t := m.Tile(x, y)
			switch {
			case t == game.Edge && y == 0:
				s.Ground = append(s.Ground, piece(GroundSheet, gWall+k, px, py))
			case t == game.Edge:
				s.Ground = append(s.Ground, piece(GroundSheet, gTrim+wallTop(room, x, y), px, py))
			case id == 26 && (t == game.Lawn || t == game.Flower):
				s.Ground = append(s.Ground, piece(TerrainSheet, Grass, px, py))
				if t == game.Flower {
					s.Ground = append(s.Ground, decal(6, px, py))
				}
			default:
				s.Ground = append(s.Ground, piece(GroundSheet, gFloor+k, px, py))
			}
			if v, ok := mats[t]; ok {
				mask := 0
				for bit, d := range [4][2]int{{0, -1}, {1, 0}, {0, 1}, {-1, 0}} {
					if m.Tile(x+d[0], y+d[1]) == t {
						mask |= 1 << bit
					}
				}
				if id == 23 {
					s.Ground = append(s.Ground, Sprite{Sheet: AerieSheet, Src: image.Rect(mask*Tile, 0, (mask+1)*Tile, Tile), X: px, Y: py})
				} else {
					s.Ground = append(s.Ground, piece(GroundSheet, gMat+16*v+mask, px, py))
				}
			}
			if t == game.Door {
				s.Ground = append(s.Ground, piece(GroundSheet, gRug, px, py))
			}
		}
	}
	if id == 23 {
		s.Ground = append(s.Ground, Sprite{Sheet: AerieSheet, Src: image.Rect(0, Tile, 3*Tile, 3*Tile), X: 7 * Tile, Y: 5 * Tile})
	}
	// Greenery stands against the back wall, never on walkable floor.
	plant := []int{BushSmall, Bush, BushSmall}[k]
	for _, p := range [][2]int{{2, 0}, {5, 0}, {11, 0}, {14, 0}} {
		if m.Passable(p[0], p[1]) {
			continue
		}
		s.Objects = append(s.Objects, prop(plant, p[0]*Tile+Tile/2, p[1]*Tile+Tile-4, p[1]*Tile+Tile))
	}
}

// wallTop picks the trimmed wall-top piece whose edges face the room.
func wallTop(room func(x, y int) bool, x, y int) int {
	n, e, s, w := room(x, y-1), room(x+1, y), room(x, y+1), room(x-1, y)
	if n || e || s || w {
		cx, cy := 1, 1
		if e {
			cx = 2
		} else if w {
			cx = 0
		}
		if n {
			cy = 0
		} else if s {
			cy = 2
		}
		return cy*3 + cx
	}
	for i, d := range [4][2]int{{-1, -1}, {1, -1}, {-1, 1}, {1, 1}} {
		if room(x+d[0], y+d[1]) {
			return 9 + i
		}
	}
	return 13
}

// Sheets lists the artwork a scene needs.
func (s Scene) Sheets() []string {
	var out []string
	for _, list := range [][]Sprite{s.Ground, s.Water, s.Objects} {
		for _, sp := range list {
			if !slices.Contains(out, sp.Sheet) {
				out = append(out, sp.Sheet)
			}
		}
	}
	return out
}

// Characters use Universal LPC walk sheets: nine 64px frames for each of four rows, then
// PersonBreath, the frame that alternates with the standing frame 0 while a character is idle.
const (
	personSize   = 64
	PersonBreath = 9
)

// personRow maps game directions (down, left, right, up) to sheet rows (up, left, down, right).
var personRow = [4]int{2, 1, 3, 0}

// PersonSheet names a character's sheet; looks index the sheets generated by tools/assetgen.
func PersonSheet(look int) string { return fmt.Sprintf("person-%d.png", look) }

// PersonAt places a character whose feet rest on the tile at world pixels (x, y).
func PersonAt(look, x, y, dir, frame int) Sprite {
	return PersonFrame(PersonSheet(look), x, y, dir, frame)
}

func PersonFrame(sheet string, x, y, dir, frame int) Sprite {
	row := personRow[clamp(dir, 0, 3)]
	return Sprite{Sheet: sheet, Src: image.Rect(frame*personSize, row*personSize, frame*personSize+personSize, row*personSize+personSize),
		X: x - (personSize-Tile)/2, Y: y + Tile - personSize + 2, Depth: y + Tile}
}

// Person places a character standing on tile (tx, ty).
func Person(look, tx, ty, dir, frame int) Sprite { return PersonAt(look, tx*Tile, ty*Tile, dir, frame) }
