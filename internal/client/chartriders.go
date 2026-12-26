package client

import (
	"cmp"
	"fmt"
	"slices"
	"time"
)

// chartRider is another rider marked on the Local map.
type chartRider struct {
	ID   int64
	Name string
	// X and Y are the rider's tile, part way along a step while they walk.
	X, Y float64
	Tile [2]int
}

// chartRiders lists the riders the server already replicates to this client (those nearby,
// so the map shows no one the overworld would not) who stand on mapID, other than self. They
// are ordered by ID so selections and keyboard order hold steady as riders move.
func chartRiders(actors map[int64]remoteActor, self int64, mapID int, now time.Time) []chartRider {
	var out []chartRider
	for id, a := range actors {
		if id == self || a.Pos.Map != mapID {
			continue
		}
		x, y := a.point(now)
		out = append(out, chartRider{id, a.Name, x, y, [2]int{a.Pos.X, a.Pos.Y}})
	}
	slices.SortFunc(out, func(a, b chartRider) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

// details is what the map's details panel says about a selected rider.
func (r chartRider) details() (title, detail string) {
	return r.Name, fmt.Sprintf("Another rider, at %d, %d.", r.Tile[0], r.Tile[1])
}
