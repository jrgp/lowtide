package game

type Element uint8

const (
	Fire Element = iota
	Water
	Grass
	Normal
)

var Elements = [...]string{"Fire", "Water", "Grass", "Normal"}

type Move struct {
	Name           string
	Type           Element
	Power, Aim, PP int
}

var Moves = [...]Move{
	{"Bump", Normal, 26, 100, 25},
	{"Scratch", Normal, 34, 96, 20},
	{"Sparks", Fire, 38, 96, 16},
	{"Backfire", Fire, 65, 87, 10},
	{"Spout", Water, 38, 96, 16},
	{"Torrent", Water, 65, 87, 10},
	{"Burr Shot", Grass, 38, 96, 16},
	{"Bramble", Grass, 65, 87, 10},
	{"Side Swipe", Normal, 47, 94, 15},
	{"Slam", Normal, 72, 81, 8},
}

type Lesson struct{ Level, Move int }

type Species struct {
	Name, Description   string
	Type                Element
	HP, ATK, DEF, Speed int
	Catch, Curve        int
	Lessons             []Lesson
	Habitats            []string
}

var Dex = [...]Species{
	{"Smog", "A kiln gecko that basks on warm curbs.", Fire, 28, 15, 11, 14, 58, 9, []Lesson{{1, 0}, {1, 2}, {7, 1}, {12, 3}}, []string{"Sunline", "Red Grade"}},
	{"Skim", "A skimboard-flat ray with a bright sail.", Water, 30, 13, 12, 13, 61, 9, []Lesson{{1, 0}, {1, 4}, {7, 8}, {12, 5}}, []string{"Sunline", "Sawgrass"}},
	{"Burr", "A round quail in a jacket of hooked seeds.", Grass, 31, 12, 14, 12, 62, 9, []Lesson{{1, 0}, {1, 6}, {7, 1}, {12, 7}}, []string{"Sunline", "Sawgrass"}},
	{"Rev", "An armadillo whose plates glow under load.", Fire, 34, 16, 16, 9, 44, 11, []Lesson{{1, 0}, {1, 2}, {8, 8}, {14, 3}}, []string{"Red Grade"}},
	{"Wick", "A long-legged brush bird with a live coal crest.", Fire, 26, 17, 10, 19, 40, 11, []Lesson{{1, 1}, {1, 2}, {9, 8}, {15, 3}}, []string{"Red Grade"}},
	{"Gulp", "A blue pelican that stores rain in its pouch.", Water, 35, 14, 13, 11, 52, 10, []Lesson{{1, 0}, {1, 4}, {8, 8}, {13, 5}}, []string{"Sunline", "Sawgrass"}},
	{"Lock", "A squat gator that shuts its jaw like a gate.", Water, 35, 18, 15, 8, 40, 11, []Lesson{{1, 1}, {1, 4}, {9, 8}, {14, 5}}, []string{"Sawgrass"}},
	{"Sedge", "A marsh snake with a crown of reed blades.", Grass, 27, 16, 11, 18, 48, 10, []Lesson{{1, 1}, {1, 6}, {8, 8}, {13, 7}}, []string{"Sawgrass", "Red Grade"}},
	{"Knap", "A broad tortoise with a succulent garden shell.", Grass, 39, 13, 19, 7, 42, 11, []Lesson{{1, 0}, {1, 6}, {8, 8}, {14, 7}}, []string{"Sawgrass"}},
	{"Pogo", "A black-tailed hare that hops over mailboxes.", Normal, 27, 14, 10, 20, 66, 8, []Lesson{{1, 0}, {1, 1}, {7, 8}, {12, 9}}, []string{"Sunline", "Red Grade"}},
}

var Effect = [4][4]int{{50, 50, 200, 100}, {200, 50, 50, 100}, {50, 200, 50, 100}, {100, 100, 100, 100}}

type Item struct {
	Name        string
	Price, Heal int
	Catch       int
}

var Items = [...]Item{{"Snare", 30, 0, 100}, {"Grip Snare", 70, 0, 150}, {"Tonic", 25, 30, 0}}
