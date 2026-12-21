package game

import "slices"

const (
	AtlasW = 208
	AtlasH = 180
)

type District struct {
	ID, X, Y                  int
	Name, Description, Gym    string
	Links                     []int
	Shop, Heal, Trainer       bool
	Badge, MinLevel, MaxLevel int
}

type Atlas struct {
	Districts []District
	Names     []string
	Parents   []int
	Badges    []int
}

func districtID(id int) int {
	m := World[id]
	if m.Region == nil && len(m.Exits) > 0 {
		return m.Exits[0].To.Map
	}
	return id
}

func WorldAtlas() Atlas {
	a := Atlas{Names: make([]string, len(World)), Parents: make([]int, len(World)), Badges: make([]int, len(World))}
	for id, m := range World {
		a.Names[id] = m.Name
		a.Parents[id] = districtID(id)
		for _, t := range Trainers[id] {
			if t.Badge != 0 {
				a.Badges[id] = t.Badge
			}
		}
	}
	for id, m := range World {
		if m.Region == nil {
			continue
		}
		d := District{ID: id, X: m.Region.X, Y: m.Region.Y, Name: m.Name, Description: m.Subtitle}
		for _, e := range m.Exits {
			to := e.To.Map
			if World[to].Region == nil {
				if a.Badges[to] > d.Badge {
					d.Badge, d.Gym = a.Badges[to], World[to].Name
				}
			} else if !slices.Contains(d.Links, to) {
				d.Links = append(d.Links, to)
			}
		}
		for _, n := range m.NPCs {
			switch n.Role {
			case "heal":
				d.Heal = true
			case "shop":
				d.Shop = true
			case "trainer":
				d.Trainer = true
			}
		}
		if lo, hi, ok := wildLevels(id); ok {
			d.MinLevel, d.MaxLevel = lo, hi
		} else if d.Badge > 0 {
			for _, e := range m.Exits {
				for _, t := range Trainers[e.To.Map] {
					if t.Badge == d.Badge {
						d.MinLevel, d.MaxLevel = t.Level, t.Level+len(t.Team)-1
					}
				}
			}
		}
		a.Districts = append(a.Districts, d)
	}
	return a
}

type Landmark struct {
	X, Y        float64 // Tile centers; adjacent road exits share a marker.
	Icon        int
	Label       string
	Description string
}

const (
	MarkHeal = iota
	MarkShop
	MarkGym
	MarkTrainer
	MarkExit
	MarkDoor
	MarkGuide
	MarkPlayer
	MarkEarned
)

func (a Atlas) Landmarks(m Map) []Landmark {
	var out []Landmark
	for _, npc := range m.NPCs {
		icon := MarkGuide
		desc := npc.Text
		switch npc.Role {
		case "heal":
			icon, desc = MarkHeal, "Restores your party for free."
		case "shop":
			icon, desc = MarkShop, "Snares and tonics for sale."
		case "trainer":
			icon, desc = MarkTrainer, "Challenge this trainer to battle."
		}
		out = append(out, Landmark{float64(npc.X) + .5, float64(npc.Y) + .5, icon, npc.Name, desc})
	}
	for _, e := range m.Exits {
		to := e.To.Map
		if to < 0 || to >= len(a.Names) {
			continue
		}
		icon := MarkExit
		if m.Tile(e.X, e.Y) == Door {
			icon = MarkDoor
			if a.Badges[to] != 0 {
				icon = MarkGym
			}
		}
		x, y := float64(e.X)+.5, float64(e.Y)+.5
		duplicate := false
		for j := range out {
			l := &out[j]
			if icon == MarkExit && l.Icon == icon && l.Label == a.Names[to] &&
				(l.X == x && l.Y-y <= 1 && y-l.Y <= 1 || l.Y == y && l.X-x <= 1 && x-l.X <= 1) {
				l.X, l.Y = (l.X+x)/2, (l.Y+y)/2
				duplicate = true
				break
			}
		}
		if !duplicate {
			out = append(out, Landmark{x, y, icon, a.Names[to], "Leads to " + a.Names[to] + "."})
		}
	}
	for y := range m.H {
		for x := range m.W {
			if m.Tile(x, y) != Door || slices.ContainsFunc(m.Exits, func(e Exit) bool { return e.X == x && e.Y == y }) {
				continue
			}
			out = append(out, Landmark{float64(x) + .5, float64(y) + .5, MarkDoor, "Entrance", "Building entrance."})
		}
	}
	return out
}
