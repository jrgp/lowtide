package game

import (
	"math/rand/v2"
)

const (
	Lawn = iota
	Road
	Sand
	Surf
	Brush
	Palm
	Pine
	Fence
	Roof
	Wall
	Door
	Walk
	Floor
	Edge
	FireMat
	WaterMat
	GrassMat
	SignTile
	Stone
	Flower
	RoadLower
)

type Pos struct{ Map, X, Y int }
type RegionPoint struct{ X, Y int }
type Exit struct {
	X, Y int
	To   Pos
}
type NPC struct {
	// Look picks the character artwork (person-<Look>.png); looks 0-5 are reserved for riders.
	X, Y, Look       int
	Name, Role, Text string
}
type Map struct {
	Name, Subtitle string
	W, H           int
	// Theme picks the scenery palette and Backdrop the battle scene; see internal/scenery
	// and the client's battle presentation.
	Theme, Backdrop int
	Tiles           []int
	Exits           []Exit
	NPCs            []NPC
	Region          *RegionPoint `json:",omitempty"`
	Landing         *RegionPoint `json:"-"`
	// Covered marks otherwise walkable tiles that scenery art occupies or hides; see props.go.
	Covered []bool `json:",omitempty"`
	layout  string
}

type Trainer struct {
	Team                []int
	Level, Badge, Prize int
}

var BadgeNames = [...]string{"Water", "Grass", "Fire", "Electric", "Flying", "Poison", "Ice"}

// GymRematches are fixed endgame teams; the level is the first monster's level and
// subsequent opponents are one level higher, matching the ordinary trainer format.
var GymRematches = map[int]Trainer{
	7:  {Team: []int{64, 68, 14, 24, 76, 66}, Level: 45, Badge: 1, Prize: 2_500},
	8:  {Team: []int{65, 69, 77, 29, 32, 73}, Level: 47, Badge: 2, Prize: 2_750},
	9:  {Team: []int{63, 67, 75, 18, 41, 33}, Level: 49, Badge: 3, Prize: 3_000},
	22: {Team: []int{50, 54, 58, 70, 79, 62}, Level: 51, Badge: 4, Prize: 3_250},
	23: {Team: []int{51, 59, 66, 55, 71, 43}, Level: 53, Badge: 5, Prize: 3_500},
	24: {Team: []int{53, 57, 61, 73, 33, 77}, Level: 55, Badge: 6, Prize: 3_750},
	25: {Team: []int{52, 56, 60, 72, 18, 74}, Level: 57, Badge: 7, Prize: 4_000},
}

var (
	Start    = Pos{0, 6, 12}
	Trainers = map[int]map[int]Trainer{
		1:  {0: {[]int{9, 13}, 4, 0, 65}},
		3:  {0: {[]int{2, 25}, 8, 0, 90}},
		5:  {0: {[]int{40, 7}, 12, 0, 115}},
		10: {3: {[]int{50, 58}, 21, 0, 260}},
		11: {3: {[]int{51, 71}, 27, 0, 330}},
		12: {3: {[]int{53, 73}, 33, 0, 390}},
		13: {3: {[]int{52, 72}, 39, 0, 450}},
		7:  {0: {[]int{1}, 6, 0, 70}, 1: {[]int{30, 6}, 8, 1, 210}},
		8:  {0: {[]int{2, 28}, 10, 0, 95}, 1: {[]int{7, 29}, 12, 2, 290}},
		9:  {0: {[]int{0, 42}, 14, 0, 130}, 1: {[]int{3, 45, 0}, 16, 3, 380}},
		22: {0: {[]int{50, 58}, 23, 0, 300}, 1: {[]int{50, 58, 70}, 24, 4, 720}},
		23: {0: {[]int{51, 66}, 29, 0, 380}, 1: {[]int{55, 71, 43}, 30, 5, 930}},
		24: {0: {[]int{53, 57}, 35, 0, 480}, 1: {[]int{53, 57, 73}, 36, 6, 1_160}},
		25: {0: {[]int{52, 56}, 41, 0, 600}, 1: {[]int{52, 56, 72}, 42, 7, 1_420}},
		26: {
			0: {[]int{51, 55}, 31, 0, 360},
			1: {[]int{53, 57}, 33, 0, 400},
		},
		27: {0: {[]int{52, 56}, 40, 0, 520}},
	}
)

func (m Map) Tile(x, y int) int {
	if x < 0 || y < 0 || x >= m.W || y >= m.H {
		return Edge
	}
	return m.Tiles[y*m.W+x]
}

// walkable reports whether tile kind t can be walked on where nothing stands on it.
func walkable(t int) bool {
	switch t {
	case Lawn, Road, Sand, Brush, Door, Walk, Floor, FireMat, WaterMat, GrassMat, Flower, RoadLower:
		return true
	}
	return false
}

func (m Map) Passable(x, y int) bool {
	if walkable(m.Tile(x, y)) {
		if i := y*m.W + x; len(m.Covered) == len(m.Tiles) && m.Covered[i] {
			return false
		}
		for _, npc := range m.NPCs {
			if npc.X == x && npc.Y == y {
				return false
			}
		}
		return true
	}
	return false
}

var DX = [...]int{0, -1, 1, 0}
var DY = [...]int{1, 0, 0, -1}

func Step(p Pos, dir int) (Pos, bool) {
	if p.Map < 0 || p.Map >= len(World) {
		return p, false
	}
	return World[p.Map].Step(p, dir)
}

func (m Map) Step(p Pos, dir int) (Pos, bool) {
	if dir < 0 || dir >= len(DX) {
		return p, false
	}
	x, y := p.X+DX[dir], p.Y+DY[dir]
	if !m.Passable(x, y) {
		return p, false
	}
	for _, e := range m.Exits {
		if e.X == x && e.Y == y {
			return e.To, true
		}
	}
	return Pos{p.Map, x, y}, true
}

func Nearby(a, b Pos, r int) bool {
	dx, dy := a.X-b.X, a.Y-b.Y
	return a.Map == b.Map && dx >= -r && dx <= r && dy >= -r && dy <= r
}

func Encounter(p Pos) (int, int, bool) {
	pool := wild[p.Map]
	if len(pool) == 0 || World[p.Map].Tile(p.X, p.Y) != Brush || rand.IntN(100) >= 19 {
		return 0, 0, false
	}
	lo, hi, _ := wildLevels(p.Map)
	total := 0
	for _, slot := range pool {
		total += slot.weight
	}
	roll := rand.IntN(total)
	for _, slot := range pool {
		if roll < slot.weight {
			return slot.species, lo + rand.IntN(hi-lo+1), true
		}
		roll -= slot.weight
	}
	panic("invalid encounter weights")
}
