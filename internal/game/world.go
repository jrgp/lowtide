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
	W, H, Theme    int
	Tiles          []int
	Exits          []Exit
	NPCs           []NPC
	Region         *RegionPoint `json:",omitempty"`
}

type Trainer struct {
	Team                []int
	Level, Badge, Prize int
}

var (
	Start    = Pos{0, 6, 12}
	World    = maps()
	Trainers = map[int]map[int]Trainer{
		1: {0: {[]int{9, 13}, 4, 0, 65}},
		3: {0: {[]int{2, 25}, 8, 0, 90}},
		5: {0: {[]int{40, 7}, 12, 0, 115}},
		7: {0: {[]int{1}, 6, 0, 70}, 1: {[]int{30, 6}, 8, 1, 210}},
		8: {0: {[]int{2, 28}, 10, 0, 95}, 1: {[]int{7, 29}, 12, 2, 290}},
		9: {0: {[]int{0, 42}, 14, 0, 130}, 1: {[]int{3, 45, 0}, 16, 3, 380}},
	}
)

func (m Map) Tile(x, y int) int {
	if x < 0 || y < 0 || x >= m.W || y >= m.H {
		return Edge
	}
	return m.Tiles[y*m.W+x]
}

func (m Map) Passable(x, y int) bool {
	switch m.Tile(x, y) {
	case Lawn, Road, Sand, Brush, Door, Walk, Floor, FireMat, WaterMat, GrassMat, Flower, RoadLower:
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

func wildLevels(id int) (lo, hi int, ok bool) {
	if len(wild[id]) == 0 {
		return 0, 0, false
	}
	lo = 2 + (id-1)*2
	return lo, lo + 2, true
}

func (m *Map) rect(x, y, w, h, t int) {
	for j := y; j < y+h; j++ {
		for i := x; i < x+w; i++ {
			m.Tiles[j*m.W+i] = t
		}
	}
}

func newMap(name, sub string, w, h, theme, fill int) Map {
	m := Map{Name: name, Subtitle: sub, W: w, H: h, Theme: theme, Tiles: make([]int, w*h)}
	m.rect(0, 0, w, h, Edge)
	m.rect(1, 1, w-2, h-2, fill)
	return m
}

func building(m *Map, x, y, w int, open bool) {
	m.rect(x, y, w, 2, Roof)
	m.rect(x, y+2, w, 2, Wall)
	if open {
		m.rect(x+w/2, y+3, 1, 1, Door)
	}
}

func maps() []Map {
	names := []string{"Del Mar", "Sunline", "Key Largo", "Sawgrass", "Palmetto", "Red Grade", "Mesa Vista"}
	subs := []string{"The coast is clear", "Dunes & beach grass", "Harbor of the Water Gym", "The inland wetlands", "Home of the Grass Gym", "A climb through red rock", "Home of the Fire Gym"}
	regions := [...]RegionPoint{{31, 143}, {76, 124}, {149, 141}, {169, 91}, {104, 73}, {48, 55}, {102, 26}}
	rng := rand.New(rand.NewPCG(231, 817))
	out := make([]Map, len(names)+3)
	for id, name := range names {
		m := newMap(name, subs[id], 32, 24, id, Lawn)
		m.Region = &regions[id]
		if id == 0 || id == 1 || id == 2 {
			m.rect(1, 18, 30, 5, Sand)
			m.rect(1, 21, 30, 2, Surf)
		}
		if id == 3 {
			m.rect(3, 4, 8, 2, Surf)
			m.rect(20, 16, 9, 3, Surf)
		}
		if id == 5 || id == 6 {
			m.rect(3, 3, 25, 2, Stone)
			m.rect(5, 19, 23, 2, Stone)
		}
		for i := 0; i < 82; i++ {
			x, y := 2+rng.IntN(28), 2+rng.IntN(20)
			if m.Tile(x, y) != Lawn {
				continue
			}
			t := Flower
			if rng.IntN(4) != 0 {
				t = Palm
				if id >= 3 {
					t = Pine
				}
			}
			m.rect(x, y, 1, 1, t)
		}
		if id%2 == 1 {
			m.rect(5, 7, 8, 4, Brush)
			m.rect(20, 4, 9, 6, Brush)
			m.rect(11, 14, 9, 4, Brush)
			m.rect(16, 6, 3, 5, Lawn)
			m.NPCs = []NPC{{17, 9, 8 + id/2 + 1, []string{"", "Dale", "", "Marsh", "", "June"}[id], "trainer", "Up for a practice match?"}}
			m.rect(17, 10, 1, 2, Walk)
		} else {
			m.rect(3, 6, 26, 12, Lawn)
			m.rect(4, 10, 24, 5, Walk)
			building(&m, 5, 6, 5, false)
			building(&m, 12, 6, 5, false)
			building(&m, 23, 6, 5, id > 0)
			m.rect(4, 16, 8, 1, Fence)
			m.rect(23, 16, 5, 1, Fence)
			m.rect(8, 10, 1, 1, SignTile)
			text := "Welcome! Follow the road east to Sunline. Step into tall grass to find wild monsters."
			if id > 0 {
				text = "The gym entrance is uphill, beneath the far-right roof."
			}
			m.NPCs = []NPC{{7, 10, 6, "Nurse Jo", "heal", "Your party and moves are fully restored."}, {14, 10, 7, "Clerk Sol", "shop", "Grab supplies before you hit the road."}, {19, 10, 8, "Local", "guide", text}}
			if id > 0 {
				gym := 6 + id/2
				m.Exits = append(m.Exits, Exit{25, 9, Pos{gym, 8, 13}})
				build := newMap([]string{"Water Gym", "Grass Gym", "Fire Gym"}[id/2-1], "Train here, then challenge the leader", 17, 15, id, Floor)
				mat := []int{WaterMat, GrassMat, FireMat}[id/2-1]
				build.rect(5, 3, 7, 9, mat)
				for _, x := range []int{2, 14} {
					build.rect(x, 3, 1, 1, mat)
					build.rect(x, 8, 1, 1, mat)
				}
				build.rect(8, 14, 1, 1, Door)
				build.Exits = []Exit{{8, 14, Pos{id, 25, 10}}}
				build.NPCs = []NPC{{7, 8, 11 + id/2, "Gym Trainer", "trainer", "Here for a warm-up?"}, {8, 4, 14 + id/2, []string{"Captain Rio", "Gardener Lee", "Chief Ash"}[id/2-1], "trainer", "Let's see what your party can do."}}
				out[gym] = build
			}
		}
		m.rect(1, 11, 30, 1, Road)
		m.rect(1, 12, 30, 1, RoadLower)
		if id > 0 {
			m.rect(0, 11, 1, 1, Road)
			m.rect(0, 12, 1, 1, RoadLower)
			for y := 11; y <= 12; y++ {
				m.Exits = append(m.Exits, Exit{0, y, Pos{id - 1, 30, y}})
			}
		}
		if id < 6 {
			m.rect(31, 11, 1, 1, Road)
			m.rect(31, 12, 1, 1, RoadLower)
			for y := 11; y <= 12; y++ {
				m.Exits = append(m.Exits, Exit{31, y, Pos{id + 1, 1, y}})
			}
		}
		out[id] = m
	}
	return out
}
