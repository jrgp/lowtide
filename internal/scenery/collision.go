package scenery

import (
	"image/color"
	"slices"

	"lowtide/internal/game"
)

// Tints of the developer collision overlay (the game's ?collision and scenepreview -collision).
var (
	WalkableTint  = color.NRGBA{0, 200, 0, 60}    // walkable
	BehindTint    = color.NRGBA{0, 190, 255, 100} // walkable, behind a canopy, roof or other tall art
	BlockedTint   = color.NRGBA{230, 0, 0, 100}   // solid terrain, buildings, prop bases and NPCs
	FootprintTint = color.NRGBA{255, 160, 0, 130} // walkable ground under the spreading base of a prop
	ExitTint      = color.NRGBA{40, 80, 255, 150} // an exit to another map
)

// CollisionTint is the overlay colour of tile (x, y) of m, by the shared collision rule.
// overhang is m.Overhang(id), which shows where riders walk behind scenery.
func CollisionTint(m game.Map, overhang []int, x, y int) color.NRGBA {
	switch i := y*m.W + x; {
	case slices.ContainsFunc(m.Exits, func(e game.Exit) bool { return e.X == x && e.Y == y }):
		return ExitTint
	case m.Passable(x, y) && i < len(overhang) && overhang[i] >= game.Hidden:
		return BehindTint
	case m.Passable(x, y):
		return WalkableTint
	case i < len(m.Footprint) && m.Footprint[i]:
		return FootprintTint
	}
	return BlockedTint
}
