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
	Path
	Plaza
	Deck
	Bench
	Lamp
	Fountain
	Crate
	Stall
	Rail
	Statue
	Table
	Boat
	Planter
	Hedge
	// Furniture inside clinics and shops; see rooms.go. A Bed is two tiles tall and drawn
	// once, from its bottom tile.
	Counter
	Shelf
	Healer
	Bed
)

type Pos struct{ Map, X, Y int }
type RegionPoint struct{ X, Y int }
type Exit struct {
	X, Y int
	To   Pos
}
type NPC struct {
	// Look picks the character artwork (person-<Look>.png); looks 0-5 are reserved for riders.
	X, Y, Look int
	// Role is heal, shop, guide or trainer, or local for townsfolk who only chat.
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
	// Footprint marks otherwise walkable tiles that a prop's base stands on; see props.go.
	Footprint []bool `json:",omitempty"`
	// Room is 1 + the clinic or shop interior's row in rooms.png, or 0 for every other map.
	Room   int `json:",omitempty"`
	layout string
}

type Trainer struct {
	// ID identifies an ordinary trainer or a gym rematch team in saved progress
	// (player_trainer_wins), so it never changes once released. Gym leaders' first-time
	// teams have none.
	ID                  int
	Team                []int
	Level, Badge, Prize int
	// Greeting is the challenge the trainer offers when talked to, before the rider
	// chooses to battle; the NPC's Text opens the battle itself.
	Greeting string
}

// Openers are the trainers who welcome new riders near Start, by map and NPC index. Until
// a rider first beats one, it sends only the monster from its team that the rider's lead
// fares best against, at the trainer's level (see Player.offer); from then on it rematches
// like any other trainer. Its team holds a Grass, a Fire and a Water monster, so each
// starter has one it clearly beats.
var Openers = map[int]map[int]bool{0: {4: true}}

var BadgeNames = [...]string{"Water", "Grass", "Fire", "Electric", "Flying", "Poison", "Ice"}

// GymRematches are the starting points of each rider's gym rematches: the ID keys their
// rematch wins, the team size and level are those of the first rematch, and the team
// itself is redrawn from the gym's element by Trainer.Rematch. The level is the first
// monster's level and subsequent opponents are one level higher, matching the ordinary
// trainer format.
var GymRematches = map[int]Trainer{
	7:  {ID: 18, Team: []int{64, 68, 14, 24, 76, 66}, Level: 45, Badge: 1, Prize: 2_500, Greeting: "Back for another voyage? My full crew is on deck this time."},
	8:  {ID: 19, Team: []int{65, 69, 77, 29, 32, 73}, Level: 47, Badge: 2, Prize: 2_750, Greeting: "The whole garden is in bloom now. Let's see if your team can weather all of it."},
	9:  {ID: 20, Team: []int{63, 67, 75, 18, 41, 33}, Level: 49, Badge: 3, Prize: 3_000, Greeting: "The forge burns hottest for champions. Ready to face my strongest flames?"},
	22: {ID: 21, Team: []int{50, 54, 58, 70, 79, 62}, Level: 51, Badge: 4, Prize: 3_250, Greeting: "A champion on my boardwalk! The storm's at full strength tonight. Ride it with me."},
	23: {ID: 22, Team: []int{51, 59, 66, 55, 71, 43}, Level: 53, Badge: 5, Prize: 3_500, Greeting: "Back at the aerie, champion? My whole flock is flying today."},
	24: {ID: 23, Team: []int{53, 57, 61, 73, 33, 77}, Level: 55, Badge: 6, Prize: 3_750, Greeting: "Champions make the finest test subjects. My complete collection is waiting."},
	25: {ID: 24, Team: []int{52, 56, 60, 72, 18, 74}, Level: 57, Badge: 7, Prize: 4_000, Greeting: "The summit is never the same climb twice. Shall we see how far you've come?"},
}

var (
	Start    = Pos{0, 6, 12}
	Trainers = map[int]map[int]Trainer{
		0:  {4: {25, []int{15, 18, 20}, 3, 0, 50, "Welcome to Lowtide! Want to try a friendly duel?"}},
		1:  {0: {1, []int{9, 13}, 4, 0, 65, "Sunline's dunes make a perfect practice ring. Care to trade a few moves?"}},
		3:  {0: {2, []int{2, 25}, 8, 0, 90, "The wetlands toughen up every team. Want to see how yours holds up?"}},
		5:  {0: {3, []int{40, 7}, 12, 0, 115, "This red rock makes a fine arena. Fancy a match on the climb?"}},
		10: {1: {4, []int{50, 58}, 21, 0, 260, "Carmel's cliffs echo every hit. Let's make some noise!"}},
		11: {1: {5, []int{51, 71}, 27, 0, 330, "I haul stone all day, and my monsters are just as sturdy. Want to find out?"}},
		12: {1: {6, []int{53, 73}, 33, 0, 390, "I keep these marsh paths clear. Prove your team can handle them."}},
		13: {1: {7, []int{52, 72}, 39, 0, 450, "The next lift won't be along for a while. A quick battle to pass the time?"}},
		7:  {0: {8, []int{1}, 6, 0, 70, "Captain Rio's crew warms up here. Splash around with me first?"}, 1: {0, []int{30, 6}, 8, 1, 210, "Welcome to the Key Largo Gym! Can your team weather my Water monsters?"}},
		8:  {0: {9, []int{2, 28}, 10, 0, 95, "Every gardener starts with the basics. Warm up against my sprouts?"}, 1: {0, []int{7, 29}, 12, 2, 290, "Welcome to the Palmetto Gym! Think your team can handle my Grass monsters?"}},
		9:  {0: {10, []int{0, 42}, 14, 0, 130, "Feel that heat? That's just the warm-up. Ready?"}, 1: {0, []int{3, 45, 0}, 16, 3, 380, "Welcome to the Mesa Vista Gym! Let's see if your team can stand my Fire monsters."}},
		22: {0: {11, []int{50, 58}, 23, 0, 300, "The boardwalk crackles before a storm. Race you to the first spark?"}, 1: {0, []int{50, 58, 70}, 24, 4, 720, "Welcome to the Carmel Gym! My Electric monsters ride every storm. Can you keep up?"}},
		23: {0: {12, []int{51, 66}, 29, 0, 380, "Updrafts carry riders up to the leader. Test your wings with me first?"}, 1: {0, []int{55, 71, 43}, 30, 5, 930, "Welcome to the Sierra Vista Gym! Can your team keep pace with my Flying monsters?"}},
		24: {0: {13, []int{53, 57}, 35, 0, 480, "These old halls test everyone who enters. Shall we begin?"}, 1: {0, []int{53, 57, 73}, 36, 6, 1_160, "Welcome to the St. Augustine Gym. My Poison monsters are an education. Ready to learn?"}},
		25: {0: {14, []int{52, 56}, 41, 0, 600, "Stretch those legs! A practice run before the summit?"}, 1: {0, []int{52, 56, 72}, 42, 7, 1_420, "Welcome to the Tahoe Gym. My Ice monsters reward patience. Do you have it?"}},
		26: {
			0: {15, []int{51, 55}, 31, 0, 360, "Few riders make it this deep into the fort. A match in the courtyard?"},
			1: {16, []int{53, 57}, 33, 0, 400, "I watch for riders who think they're ready. Are you one of them?"},
		},
		27: {0: {17, []int{52, 56}, 40, 0, 520, "Patrol's quiet today. Fancy a practice run against my team?"}},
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
	case Lawn, Road, Sand, Brush, Door, Walk, Floor, FireMat, WaterMat, GrassMat, Flower, RoadLower, Path, Plaza, Deck:
		return true
	}
	return false
}

func (m Map) Passable(x, y int) bool {
	if walkable(m.Tile(x, y)) {
		if i := y*m.W + x; len(m.Footprint) == len(m.Tiles) && m.Footprint[i] {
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
