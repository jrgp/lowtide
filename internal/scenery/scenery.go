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
	FenceSheet   = "fences.png"
	// Clinic and shop floors, walls and furniture from tools/assetgen/rooms.py.
	RoomSheet = "rooms.png"
	// Animation frames from tools/assetgen/motion.py.
	DoorSheet  = "doors.png"
	SwaySheet  = "sway.png"
	ShoreSheet = "shore.png"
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
	Lagoon    // shallow turquoise water
	SandWhite // bleached quartz sand
	StoneWhite
	Mudstone // grey headland rock
)

// Paving is painted as a terrain too: Paving+style is a plaza paving style of ground.png. Its
// pieces are cut to StoneTan's transitions, so StoneTan's foam row edges paved shores.
const Paving = 32

// Lower terrains are painted first; higher ones overlap their edges. Paving lies over paths
// and under lawns, so plazas meet grass the way routes' paths do.
var ranks = [...]int{Water: 0, Lagoon: 0, WaterGreen: 1, Sand: 2, SandWhite: 2, Mudstone: 3, EarthCracked: 3, DirtTan: 4,
	DirtBrown: 5, StoneTan: 6, StoneWhite: 6, GrassDead: 8, GrassLight: 9, Snow: 9, Grass: 10, GrassDark: 11}

func rank(t int) int {
	if t >= Paving {
		return 7
	}
	return ranks[t]
}

// terrainPiece is terrain t's piece for corner mask col (bit 0 NW, 1 NE, 2 SW, 3 SE); a full
// tile's variants follow in columns 16 on.
func terrainPiece(t, col int) (string, image.Rectangle) {
	if t >= Paving {
		return GroundSheet, piece(GroundSheet, plazaPiece(t-Paving)+min(col, 15), 0, 0).Src
	}
	return TerrainSheet, image.Rect(col*Tile, t*Tile, col*Tile+Tile, t*Tile+Tile)
}

// plazaPiece is the first of paving style k's 16 pieces in ground.png.
func plazaPiece(k int) int {
	if k < 3 {
		return gPlaza + 16*k
	}
	return gPlaza2 + 16*(k-3)
}

// Props in props.png; package game picks which one stands on each tile.
const (
	Palm         = game.PropPalm
	Palm2        = game.PropPalm2
	PalmTall     = game.PropPalmTall
	PalmTall2    = game.PropPalmTall2
	TreeRound    = game.PropTreeRound
	TreeOak      = game.PropTreeOak
	TreeSmall    = game.PropTreeSmall
	TreeTall     = game.PropTreeTall
	Conifer      = game.PropConifer
	ConiferSlim  = game.PropConiferSlim
	Cypress      = game.PropCypress
	Bush         = game.PropBush
	BushSmall    = game.PropBushSmall
	Saguaro      = game.PropSaguaro
	Saguaro2     = game.PropSaguaro2
	Cactus       = game.PropCactus
	PricklyPear  = game.PropPricklyPear
	Boulder      = game.PropBoulder
	Boulder2     = game.PropBoulder2
	RockPile     = game.PropRockPile
	RockRound    = game.PropRockRound
	RockBig      = game.PropRockBig
	BoulderGray  = game.PropBoulderGray
	RockPileGray = game.PropRockPileGray
	Cattails     = game.PropCattails
	Cattails2    = game.PropCattails2
	Reeds        = game.PropReeds
	TallGrass    = game.PropTallGrass
	TallGrass2   = game.PropTallGrass2
	Signpost     = game.PropSignpost
)

const (
	propW, propH, propCols = 128, 176, 8
	// Cells of sway.png crop the bottom middle of a prop cell, as motion.py does.
	swayW, swayH = 48, 80
	doorW, doorH = 32, 52
	// shore.png has a foam row per terrain row of terrain.png, then the ripple row.
	rippleRow = Mudstone + 1
)

// swayRows are the props drawn from sway.png's rows, in order.
var swayRows = []int{TallGrass, TallGrass2, Cattails, Cattails2, Reeds, game.PropPotFlowers, game.PropPotFlowers2}

// Pieces in ground.png and decals.png.
const (
	gAsphalt, gLane, gWalk, gMat, gFloor, gWall, gTrim, gRug = 0, 1, 2, 18, 66, 69, 72, 86
	gArrow                                                   = 87 // by game side: south, west, east, north
	gPlaza, gDeck, gPlaza2                                   = 96, 144, 160
	mounds, lilies, shells, pebbles                          = 9, 11, 14, 16
)

// Rows of fences.png: hedges, then fences by style.
const (
	fenceHedge = iota
	fencePicket
	fenceBeam
	fenceRope
	fenceRock
)

// Sprite is one piece of artwork placed in world pixels.
type Sprite struct {
	Sheet string
	Src   image.Rectangle
	X, Y  int
	// Depth is the world pixel row of the sprite's base: the bottom of the tile its footprint
	// or feet stand on. Objects and characters are drawn in Depth order (see Compare).
	Depth int
	// Layer breaks ties between sprites whose bases share a row.
	Layer  int
	Frames int // animated sprites step through Frames tiles to the right of Src
}

// Layers order sprites standing on the same row: scenery first, then a door swinging open over
// its building, then characters, then tall grass over the legs of whoever stands in it.
const (
	LayerScenery = iota
	LayerDoor
	LayerPerson
	LayerOverlay
)

// Compare orders overworld objects and characters for drawing: by the row their base stands
// on, so whatever stands further south is drawn in front, then by Layer. A character behind
// a tree or building (a smaller Depth) is drawn first and hidden by its canopy or roof; one in
// front of it is drawn over its trunk or walls.
func Compare(a, b Sprite) int {
	if a.Depth != b.Depth {
		return a.Depth - b.Depth
	}
	return a.Layer - b.Layer
}

// SortObjects sorts sprites into drawing order in place. The sort is stable, so equal sprites
// keep the order they were listed in and never flicker; it doesn't allocate.
func SortObjects(objects []Sprite) { slices.SortStableFunc(objects, Compare) }

// Scene is a map's artwork. Ground is painted once; Water, Foam and Objects are drawn every
// frame, and Doors over their buildings while they swing.
type Scene struct {
	W, H    int
	Ground  []Sprite
	Water   []Sprite
	Foam    []Sprite // shoreline foam and ripples, each animating on its own phase
	Objects []Sprite
	Doors   []Door
}

// Door is an enterable building's door on the Door tile at X, Y. Its Sprite's three frames
// are shut (as the building is drawn), ajar and open; it shares the building's depth.
type Door struct {
	X, Y   int
	Sprite Sprite
}

// Frames in sway.png and shore.png.
const (
	DoorShut, DoorAjar, DoorOpen = 0, 1, 2
	// Tall grass: at rest, parted around someone stepping in, then shaking right and left.
	GrassRest, GrassParted, GrassRight, GrassLeft = 0, 1, 2, 3
	ShoreFrames                                   = 4
)

// Rustles reports whether sp is tall grass that rustles as characters walk through it.
func Rustles(sp Sprite) bool { return sp.Sheet == SwaySheet && sp.Frames == 4 }

// GrassTile is the map tile under a tall grass sprite.
func GrassTile(sp Sprite) (int, int) { return (sp.X + swayW/2) / Tile, (sp.Depth - 1) / Tile }

// Sways reports whether sp is a plant that leans in the breeze.
func Sways(sp Sprite) bool { return sp.Sheet == SwaySheet && sp.Frames == 2 }

// Ripple reports whether sp is a ripple on open water rather than shoreline foam.
func Ripple(sp Sprite) bool {
	return sp.Sheet == ShoreSheet && sp.Src.Min.X == 0 && sp.Src.Min.Y == rippleRow*Tile
}

type theme struct {
	lawn, alt, brush, path, sand, water, stone int
	flowers                                    []int
	// plaza is the paving style in ground.png (cream pavers, tan cobbles, grey flagstones,
	// terracotta, pale cobbles) and rail the fences.png row drawn for Rail.
	plaza, rail int
}

var themes = []theme{
	{lawn: Grass, alt: GrassLight, brush: GrassDark, path: DirtTan, sand: Sand, water: Water, stone: EarthCracked,
		flowers: []int{0, 1, 2, 3, 6, 7}, plaza: 0, rail: fencePicket},
	{lawn: GrassLight, alt: Sand, brush: Grass, path: Sand, sand: Sand, water: Water, stone: EarthCracked,
		flowers: []int{4, 1, 9, 10}, plaza: 0, rail: fenceRope},
	{lawn: Grass, alt: Sand, brush: GrassDark, path: DirtTan, sand: Sand, water: Lagoon, stone: EarthCracked,
		flowers: []int{2, 5, 8, 0}, plaza: 0, rail: fenceRope},
	{lawn: GrassDark, alt: Grass, brush: GrassDark, path: DirtBrown, sand: Sand, water: WaterGreen, stone: EarthCracked,
		flowers: []int{5, 3, 9, 10}, plaza: 2, rail: fenceBeam},
	{lawn: Grass, alt: GrassDark, brush: GrassDark, path: DirtBrown, sand: Sand, water: WaterGreen, stone: EarthCracked,
		flowers: []int{6, 7, 8, 2, 0, 3}, plaza: 2, rail: fencePicket},
	{lawn: GrassDead, alt: DirtTan, brush: GrassDead, path: DirtTan, sand: Sand, water: Water, stone: EarthCracked,
		flowers: []int{4, 9}, plaza: 1, rail: fenceBeam},
	{lawn: DirtTan, alt: GrassDead, brush: GrassDead, path: EarthCracked, sand: Sand, water: Water, stone: EarthCracked,
		flowers: []int{4, 2}, plaza: 1, rail: fenceRock},
	{lawn: GrassLight, alt: Grass, brush: GrassDark, path: SandWhite, sand: SandWhite, water: Water, stone: Mudstone,
		flowers: []int{4, 1, 6, 9}, plaza: 0, rail: fencePicket},
	{lawn: Snow, alt: Snow, brush: Snow, path: StoneTan, sand: Snow, water: Water, stone: StoneTan,
		flowers: []int{4, 9}, plaza: 2, rail: fenceBeam},
	// Spanish colonial coast: pale stone lanes, terracotta squares and rock seawalls.
	{lawn: Grass, alt: GrassLight, brush: GrassDark, path: StoneWhite, sand: Sand, water: Water, stone: StoneTan,
		flowers: []int{6, 7, 2, 0}, plaza: 3, rail: fenceRock},
	// Highland meadow: dry grass, grey rock ledges and pale cobbled terraces.
	{lawn: Grass, alt: GrassDead, brush: GrassDark, path: DirtBrown, sand: DirtTan, water: Water, stone: Mudstone,
		flowers: []int{4, 1, 9, 10}, plaza: 4, rail: fenceBeam},
}

func hash(id, x, y, salt int) int { return game.Vary(id, x, y, salt) }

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

func town(m game.Map) bool { return m.Town() }

func clamp(v, lo, hi int) int { return max(lo, min(hi, v)) }

func propRect(i int) image.Rectangle {
	return image.Rect(i%propCols*propW, i/propCols*propH, i%propCols*propW+propW, i/propCols*propH+propH)
}

// prop places a prop's foot at (fx, fy) in world pixels.
func prop(i, fx, fy, depth int) Sprite {
	return Sprite{Sheet: PropSheet, Src: propRect(i), X: fx - propW/2, Y: fy - propH + 8, Depth: depth}
}

// swaying draws prop i, standing at fx, fy, from sway.png with frames frames.
func swaying(i, fx, fy, depth, frames int) Sprite {
	row := slices.Index(swayRows, i)
	return Sprite{Sheet: SwaySheet, Src: image.Rect(0, row*swayH, swayW, row*swayH+swayH),
		X: fx - swayW/2, Y: fy - swayH + 8, Depth: depth, Frames: frames}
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
			t := surface(m, x, y)
			if t == game.Edge {
				t = surface(m, clamp(x, 1, m.W-2), clamp(y, 1, m.H-2))
			}
			v := th.lawn
			switch t {
			case game.Path:
				v = th.path
			case game.Plaza:
				v = Paving + th.plaza
			case game.Deck:
				// Boardwalks stand over the water beside them, or on the beach.
				v = th.sand
				for dy := -1; dy <= 1; dy++ {
					for dx := -1; dx <= 1; dx++ {
						if n := m.Tile(x+dx, y+dy); n == game.Surf || n == game.Boat {
							v = th.water
						}
					}
				}
			case game.Boat:
				v = th.water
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
			case game.Door:
				if paved(m, x, y) {
					v = Paving + th.plaza
				} else if patch(id, x, y) > .6 {
					v = th.alt
				}
			case game.Road, game.RoadLower, game.Walk:
				if urban && paved(m, x, y) {
					v = Paving + th.plaza
				} else if !urban {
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
	s.paint(id, m.W, m.H, at, func(x, y int) bool { return surface(m, x, y) == game.Deck })
	s.pave(m)
	s.overlay(id, m, urban)
	s.decorate(id, m, th, urban, at)
	return s
}

// paint lays terrain layers from lowest to highest rank on a grid offset by half a tile, so
// each transition sits on the boundary between two logical tiles.
func (s *Scene) paint(id, w, h int, at func(x, y int) int, covered func(x, y int) bool) {
	var present []int
	for y := range h {
		for x := range w {
			if t := at(x, y); !slices.Contains(present, t) {
				present = append(present, t)
			}
		}
	}
	slices.SortFunc(present, func(a, b int) int { return rank(a) - rank(b) })
	variant := func(x, y int) int {
		if v := hash(id, x, y, 3) % 10; v >= 7 {
			return 17 + v%3
		}
		return 16
	}
	base := present[0]
	for y := range h {
		for x := range w {
			sheet, src := terrainPiece(base, variant(x, y))
			s.Ground = append(s.Ground, Sprite{Sheet: sheet, Src: src, X: x * Tile, Y: y * Tile})
		}
	}
	for _, t := range present[1:] {
		for j := 0; j <= h; j++ {
			for i := 0; i <= w; i++ {
				var tiles [4]int
				for bit, c := range [4][2]int{{i - 1, j - 1}, {i, j - 1}, {i - 1, j}, {i, j}} {
					tiles[bit] = at(c[0], c[1])
				}
				mask := cornerMask(t, tiles)
				col := mask
				if mask == 15 {
					col = variant(i, j)
				}
				if mask != 0 {
					sheet, src := terrainPiece(t, col)
					s.Ground = append(s.Ground, Sprite{Sheet: sheet, Src: src, X: i*Tile - Tile/2, Y: j*Tile - Tile/2})
				}
			}
		}
	}
	for y := range h {
		for x := range w {
			t := at(x, y)
			if t != Water && t != WaterGreen && t != Lagoon {
				continue
			}
			open := true
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					open = open && at(x+dx, y+dy) == t
				}
			}
			if open && !covered(x, y) {
				row := map[int]int{Water: 0, WaterGreen: 1, Lagoon: 2}[t]
				s.Water = append(s.Water, Sprite{Sheet: WaterSheet, Src: image.Rect(0, row*Tile, Tile, row*Tile+Tile),
					X: x * Tile, Y: y * Tile, Frames: 4})
				if hash(id, x, y, 17)%11 == 0 {
					s.Foam = append(s.Foam, Sprite{Sheet: ShoreSheet, Src: image.Rect(0, rippleRow*Tile, Tile, rippleRow*Tile+Tile),
						X: x * Tile, Y: y * Tile, Frames: ShoreFrames})
				}
			}
		}
	}
	s.shore(w, h, at, covered)
}

// cornerMask is the corners (bit 0 NW, 1 NE, 2 SW, 3 SE) that terrain t's layer covers where
// four tiles meet. A layer runs under every higher terrain, whose edge then overlaps it. Paving
// reaches under a higher terrain only at a plaza's own edge, and not where a lower path also
// meets it, so paving never shows through a lawn's fringe along a path.
func cornerMask(t int, tiles [4]int) int {
	mask, paved, low := 0, false, false
	for bit, n := range tiles {
		if rank(n) >= rank(t) {
			mask |= 1 << bit
		}
		paved = paved || n == t
		low = low || rank(n) < rank(t)
	}
	if t >= Paving && (!paved || low) {
		mask = 0
		for bit, n := range tiles {
			if n == t {
				mask |= 1 << bit
			}
		}
	}
	return mask
}

// shore laps foam against the land wherever the corner grid mixes water and land. The land's
// edge there is the lowest land terrain's transition piece, whose mask covers every land
// corner, so the foam drawn for that piece follows the painted coast. Boardwalks cover it.
func (s *Scene) shore(w, h int, at func(x, y int) int, covered func(x, y int) bool) {
	wet := func(t int) bool { return t == Water || t == WaterGreen || t == Lagoon }
	for j := 0; j <= h; j++ {
		for i := 0; i <= w; i++ {
			mask, land, water := 0, -1, false
			for bit, c := range [4][2]int{{i - 1, j - 1}, {i, j - 1}, {i - 1, j}, {i, j}} {
				t := at(c[0], c[1])
				if wet(t) {
					water = water || !covered(c[0], c[1])
					continue
				}
				mask |= 1 << bit
				if land < 0 || rank(t) < rank(land) {
					land = t
				}
			}
			if !water || mask == 0 || covered(i-1, j-1) || covered(i, j-1) || covered(i-1, j) || covered(i, j) {
				continue
			}
			if land >= Paving {
				land = StoneTan
			}
			x := mask * ShoreFrames * Tile
			s.Foam = append(s.Foam, Sprite{Sheet: ShoreSheet, Src: image.Rect(x, land*Tile, x+Tile, land*Tile+Tile),
				X: i*Tile - Tile/2, Y: j*Tile - Tile/2, Frames: ShoreFrames})
		}
	}
}

// surface is the ground a tile is drawn on. Decorations, hedges and rails stand on whichever
// of the lawn, paving, boardwalk, path or sidewalk mostly surrounds them, so a bench on a
// plaza sits on paving, a rail along a pier on planks and a lamp beside a lawn on grass.
func surface(m game.Map, x, y int) int {
	if t := m.Tile(x, y); !game.Decoration(t) {
		return t
	}
	count := map[int]int{}
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			n := m.Tile(x+dx, y+dy)
			switch n {
			case game.Flower:
				n = game.Lawn
			case game.Lawn, game.Plaza, game.Deck, game.Path, game.Walk, game.Sand:
			default:
				continue
			}
			count[n]++
			if dx == 0 || dy == 0 {
				count[n]++
			}
		}
	}
	best, most := game.Lawn, max(count[game.Lawn], 1)
	for _, k := range []int{game.Deck, game.Plaza, game.Walk, game.Path, game.Sand} {
		if count[k] > most {
			best, most = k, count[k]
		}
	}
	return best
}

// paved reports whether a door, street or sidewalk tile at (x, y) borders a plaza. Paving runs
// under it, so the plaza meets the door or street drawn over it without a strip of lawn.
func paved(m game.Map, x, y int) bool {
	for dir := range game.DX {
		if m.Tile(x+game.DX[dir], y+game.DY[dir]) == game.Plaza {
			return true
		}
	}
	return false
}

// pave lays boardwalk planks, edged where they meet other ground. Plazas are painted as terrain.
func (s *Scene) pave(m game.Map) {
	for y := range m.H {
		for x := range m.W {
			if surface(m, x, y) != game.Deck {
				continue
			}
			mask := 0
			for bit, d := range [4][2]int{{0, -1}, {1, 0}, {0, 1}, {-1, 0}} {
				if surface(m, x+d[0], y+d[1]) == game.Deck || x+d[0] < 0 || y+d[1] < 0 || x+d[0] >= m.W || y+d[1] >= m.H {
					mask |= 1 << bit
				}
			}
			s.Ground = append(s.Ground, piece(GroundSheet, gDeck+mask, x*Tile, y*Tile))
		}
	}
}

// fences draws hedges and rails, each joined to its neighbours of the same kind.
func (s *Scene) fences(m game.Map, th theme) {
	for y := range m.H {
		for x := range m.W {
			t := m.Tile(x, y)
			row := th.rail
			switch t {
			case game.Hedge:
				row = fenceHedge
			case game.Rail:
			default:
				continue
			}
			mask := 0
			for bit, d := range [4][2]int{{0, -1}, {1, 0}, {0, 1}, {-1, 0}} {
				if m.Tile(x+d[0], y+d[1]) == t {
					mask |= 1 << bit
				}
			}
			s.Objects = append(s.Objects, Sprite{Sheet: FenceSheet, Src: image.Rect(mask*Tile, row*Tile, mask*Tile+Tile, row*Tile+Tile),
				X: x * Tile, Y: y * Tile, Depth: (y + 1) * Tile})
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
		t := surface(m, x, y)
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
	trail := func(x, y int) bool {
		switch m.Tile(x, y) {
		case game.Road, game.RoadLower, game.Path, game.Plaza, game.Deck:
			return true
		}
		return false
	}
	for _, e := range m.Exits {
		if side := edgeSide(m, e.X, e.Y); side >= 0 && trail(e.X, e.Y) && trail(e.X-game.DX[side], e.Y-game.DY[side]) {
			s.Ground = append(s.Ground, piece(GroundSheet, gArrow+side, (e.X-game.DX[side])*Tile, (e.Y-game.DY[side])*Tile))
		}
	}
}

// doorway reports whether (x, y) is the rock between an outdoor door tile and the wall above
// it, which is paved so the path visibly leads to the building's drawn door. Stepping onto
// the door tile below already goes inside, so the paving can never be walked on.
func doorway(m game.Map, x, y int) bool { return m.Doorway(x, y) }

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
			if p := m.Prop(id, x, y); p != game.NoProp {
				fx := px + Tile/2
				if t == game.Edge {
					fx += game.EdgeJitter(id, x, y)
				}
				if slices.Contains(swayRows[2:], p) && h%3 == 0 {
					// A third of the reeds, cattails and potted flowers lean in the breeze.
					s.Objects = append(s.Objects, swaying(p, fx, foot, depth, 2))
				} else {
					s.Objects = append(s.Objects, prop(p, fx, foot, depth))
				}
			}
			switch t {
			case game.Flower:
				s.Ground = append(s.Ground, decal(pick(th.flowers, id, x, y, 2), px, py))
			case game.Brush:
				grass := swaying(TallGrass+h%2, px+Tile/2, py+Tile+8, depth, 4)
				grass.Layer = LayerOverlay
				s.Objects = append(s.Objects, grass)
			case game.Lawn:
				if h%100 < 5 {
					s.Ground = append(s.Ground, decal(pick(th.flowers, id, x, y, 6), px, py))
				} else if h%100 < 9 && !urban {
					s.Ground = append(s.Ground, decal(mounds+h%2, px, py))
				} else if h%100 < 13 && at(x, y) == GrassDead {
					s.Ground = append(s.Ground, decal(pebbles+h%4, px, py))
				}
			case game.Path:
				if h%100 < 10 {
					s.Ground = append(s.Ground, decal(pebbles+h%4, px, py))
				}
			case game.Sand:
				if h%100 < 6 {
					s.Ground = append(s.Ground, decal(shells+h%2, px, py))
				}
			case game.Surf:
				if at(x, y) == WaterGreen {
					// Cattails along the shore come from Map.Prop.
					if h%100 < 18 {
						s.Ground = append(s.Ground, decal(lilies+h%3, px, py))
					}
				}
			}
		}
	}
	s.fences(m, th)
	if urban {
		s.buildings(id, m)
	}
}

// buildings replaces each Roof/Wall footprint with its drawn building from the town's sheet.
// The art is as wide as the footprint and rises game.BuildingRise rows above it. Its depth is
// the footprint's bottom edge, so the roof hides riders walking behind the building.
func (s *Scene) buildings(id int, m game.Map) {
	for _, b := range m.Buildings(id) {
		w, h := b.W*Tile, (b.H+game.BuildingRise)*Tile
		bottom := (b.Y + b.H) * Tile
		s.Objects = append(s.Objects, Sprite{Sheet: fmt.Sprintf("town-%d.png", id),
			Src: image.Rect(b.SheetX, 0, b.SheetX+w, h), X: b.X * Tile, Y: bottom - h, Depth: bottom})
		if x, y := b.X+b.Door, b.Y+b.H-1; b.Door >= 0 && m.Tile(x, y) == game.Door {
			// The door piece sits centred in its column, 3px above the building's base.
			s.Doors = append(s.Doors, Door{X: x, Y: y, Sprite: Sprite{Sheet: DoorSheet, Src: image.Rect(0, 0, doorW, doorH),
				X: x * Tile, Y: bottom - doorH - 3, Depth: bottom, Layer: LayerDoor, Frames: 3}})
		}
	}
}

// interior lays out a gym: a wooden floor, carpeted training mats and trimmed walls.
func (s *Scene) interior(id int, m game.Map) {
	if m.Room > 0 {
		s.room(id, m)
		return
	}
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
				// Column 16 holds the terrain's full tile; lower columns are edge transitions.
				s.Ground = append(s.Ground, Sprite{Sheet: TerrainSheet, Src: image.Rect(16*Tile, Grass*Tile, 17*Tile, (Grass+1)*Tile), X: px, Y: py})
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

// Columns of a rooms.png row, which is roomH tall: floor and back wall fill its top tile, and
// furniture stands on its bottom edge.
const (
	roomH                                          = 64
	rFloor, rWall, rCounter, rShelf, rHealer, rBed = 0, 1, 2, 5, 7, 8
)

// room lays out a clinic or shop in its own row of rooms.png: floor, back wall and the
// furniture on its tiles, which stands on the bottom of its tile like a prop.
func (s *Scene) room(id int, m game.Map) {
	row := (m.Room - 1) * roomH
	top := func(col int) image.Rectangle { return image.Rect(col*Tile, row, col*Tile+Tile, row+Tile) }
	inside := func(x, y int) bool { return m.Tile(x, y) != game.Edge }
	for y := range m.H {
		for x := range m.W {
			px, py := x*Tile, y*Tile
			t := m.Tile(x, y)
			switch {
			case t == game.Edge && y == 0:
				s.Ground = append(s.Ground, Sprite{Sheet: RoomSheet, Src: top(rWall), X: px, Y: py})
			case t == game.Edge:
				s.Ground = append(s.Ground, piece(GroundSheet, gTrim+wallTop(inside, x, y), px, py))
			default:
				s.Ground = append(s.Ground, Sprite{Sheet: RoomSheet, Src: top(rFloor), X: px, Y: py})
			}
			col := -1
			switch t {
			case game.Door:
				s.Ground = append(s.Ground, piece(GroundSheet, gRug, px, py))
			case game.Counter:
				col = rCounter + 1
				if m.Tile(x-1, y) != game.Counter {
					col = rCounter
				} else if m.Tile(x+1, y) != game.Counter {
					col = rCounter + 2
				}
			case game.Shelf:
				col = rShelf + (x+y)%2
			case game.Healer:
				col = rHealer
			case game.Bed:
				// A bed is two tiles tall, drawn from its foot.
				if m.Tile(x, y+1) != game.Bed {
					col = rBed
				}
			}
			if col >= 0 {
				s.Objects = append(s.Objects, Sprite{Sheet: RoomSheet, Src: image.Rect(col*Tile, row, col*Tile+Tile, row+roomH),
					X: px, Y: py + Tile - roomH, Depth: py + Tile})
			}
			if p := m.Prop(id, x, y); p != game.NoProp {
				s.Objects = append(s.Objects, prop(p, px+Tile/2, py+Tile-4, py+Tile))
			}
		}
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
	for _, list := range [][]Sprite{s.Ground, s.Water, s.Foam, s.Objects} {
		for _, sp := range list {
			if !slices.Contains(out, sp.Sheet) {
				out = append(out, sp.Sheet)
			}
		}
	}
	if len(s.Doors) > 0 {
		out = append(out, DoorSheet)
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
		X: x - (personSize-Tile)/2, Y: y + Tile - personSize + 2, Depth: y + Tile, Layer: LayerPerson}
}

// Person places a character standing on tile (tx, ty).
func Person(look, tx, ty, dir, frame int) Sprite { return PersonAt(look, tx*Tile, ty*Tile, dir, frame) }
