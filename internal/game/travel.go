package game

import "fmt"

const FlyingPartyRequired = "Fast Travel requires a Flying monster in your party."

func (p Player) CanFly() bool {
	for _, m := range p.Party {
		if Dex[m.Species].Type == Flying {
			return true
		}
	}
	return false
}

func MapLanding(id int) (Pos, bool) {
	if id < 0 || id >= len(World) {
		return Pos{}, false
	}
	m := World[id]
	if m.Region == nil || m.Landing == nil {
		return Pos{}, false
	}
	return Pos{id, m.Landing.X, m.Landing.Y}, true
}

func init() {
	for id, m := range World {
		if m.Region == nil && m.Landing == nil {
			continue
		}
		p, ok := MapLanding(id)
		if !ok || !Standable(id)(p.X, p.Y) || !canLand(m, p.X, p.Y) {
			panic(fmt.Sprintf("map %d: invalid fast travel landing", id))
		}
	}
}

func canLand(m Map, x, y int) bool {
	tile := m.Tile(x, y)
	if tile == Brush || tile == Door || !m.Passable(x, y) {
		return false
	}
	for _, e := range m.Exits {
		if e.X == x && e.Y == y {
			return false
		}
	}
	return true
}

// RiderLanding searches actual walking paths, without crossing exits. The radius
// is measured in steps, not straight-line distance through walls.
func RiderLanding(target Pos, occupied func(Pos) bool) (Pos, bool) {
	if target.Map < 0 || target.Map >= len(World) || !Standable(target.Map)(target.X, target.Y) {
		return Pos{}, false
	}
	m := World[target.Map]
	seen := map[Pos]bool{target: true}
	queue := []Pos{target}
	for depth := 0; depth <= 6 && len(queue) > 0; depth++ {
		count := len(queue)
		for _, p := range queue[:count] {
			if p != target && canLand(m, p.X, p.Y) && !occupied(p) {
				return p, true
			}
			if depth == 6 {
				continue
			}
			for dir := range DX {
				n, ok := m.Step(p, dir)
				if ok && n == (Pos{p.Map, p.X + DX[dir], p.Y + DY[dir]}) && !seen[n] {
					seen[n] = true
					queue = append(queue, n)
				}
			}
		}
		queue = queue[count:]
	}
	return Pos{}, false
}
