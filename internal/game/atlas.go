package game

import "slices"

const (
	AtlasW = 224
	AtlasH = 208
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
	// Services is "heal" for each clinic room and "shop" for each shop room, by map id.
	Services []string
}

func districtID(id int) int {
	if id < 0 || id >= len(World) {
		return id
	}
	seen := map[int]bool{id: true}
	queue := []int{id}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if World[current].Region != nil {
			return current
		}
		for _, e := range World[current].Exits {
			if World[current].Tile(e.X, e.Y) != Door || seen[e.To.Map] {
				continue
			}
			seen[e.To.Map] = true
			queue = append(queue, e.To.Map)
		}
	}
	return id
}

func gymInFacility(id int, seen map[int]bool) (badge, gymMap int) {
	if id < 0 || id >= len(World) || seen[id] {
		return 0, 0
	}
	seen[id] = true
	for _, trainer := range Trainers[id] {
		if trainer.Badge > 0 {
			return trainer.Badge, id
		}
	}
	for _, e := range World[id].Exits {
		if World[id].Tile(e.X, e.Y) != Door || World[e.To.Map].Region != nil {
			continue
		}
		if badge, gymMap = gymInFacility(e.To.Map, seen); badge > 0 {
			return badge, gymMap
		}
	}
	return 0, 0
}

func WorldAtlas() Atlas {
	a := Atlas{Names: make([]string, len(World)), Parents: make([]int, len(World)), Badges: make([]int, len(World)),
		Services: make([]string, len(World))}
	for id, m := range World {
		a.Names[id] = m.Name
		a.Parents[id] = districtID(id)
		for _, n := range m.NPCs {
			if m.Room > 0 && (n.Role == "heal" || n.Role == "shop") {
				a.Services[id] = n.Role
			}
		}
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
				if badge, gymMap := gymInFacility(to, map[int]bool{}); badge > d.Badge {
					d.Badge, d.Gym = badge, World[gymMap].Name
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
		for _, e := range m.Exits {
			switch a.Services[e.To.Map] {
			case "heal":
				d.Heal = true
			case "shop":
				d.Shop = true
			}
		}
		if lo, hi, ok := wildLevels(id); ok {
			d.MinLevel, d.MaxLevel = lo, hi
		} else if d.Badge > 0 {
			for _, e := range m.Exits {
				if World[e.To.Map].Region != nil {
					continue
				}
				if badge, gymMap := gymInFacility(e.To.Map, map[int]bool{}); badge == d.Badge {
					for _, t := range Trainers[gymMap] {
						if t.Badge == badge {
							d.MinLevel, d.MaxLevel = t.Level, t.Level+len(t.Team)-1
						}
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
	MarkRider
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
		case "local":
			// Townsfolk are only local colour; the map marks people with a job.
			continue
		}
		out = append(out, Landmark{float64(npc.X) + .5, float64(npc.Y) + .5, icon, npc.Name, desc})
	}
	for _, e := range m.Exits {
		to := e.To.Map
		if to < 0 || to >= len(a.Names) {
			continue
		}
		icon := MarkExit
		desc := "Leads to " + a.Names[to] + "."
		if m.Tile(e.X, e.Y) == Door {
			icon = MarkDoor
			if a.Badges[to] != 0 {
				icon = MarkGym
			}
			if to < len(a.Services) {
				switch a.Services[to] {
				case "heal":
					icon, desc = MarkHeal, "Restores your party for free."
				case "shop":
					icon, desc = MarkShop, "Snares and tonics for sale."
				}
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
			out = append(out, Landmark{x, y, icon, a.Names[to], desc})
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
