//go:build js && wasm

package client

import (
	"image/color"
	"net/url"
	"strings"
	"syscall/js"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
	"lowtide/internal/game"
	"lowtide/internal/scenery"
)

// Developers open the game with ?collision to tint the overworld by the shared collision rule:
// green tiles are walkable, red ones are blocked, amber ones are blocked because scenery art
// covers them and blue ones are exits to another map. Players never see it.
var collisionOverlay = func() bool {
	search := js.Global().Get("location").Get("search").String()
	query, err := url.ParseQuery(strings.TrimPrefix(search, "?"))
	return err == nil && query.Has("collision")
}()

var (
	walkableTint = color.RGBA{0, 90, 0, 70}
	blockedTint  = color.RGBA{110, 0, 0, 90}
	coveredTint  = color.RGBA{120, 80, 0, 110}
	exitTint     = color.RGBA{0, 40, 140, 130}
)

func drawCollision(dst *ebiten.Image, m game.Map, camX, camY int) {
	const t = scenery.Tile
	w, h := dst.Bounds().Dx(), dst.Bounds().Dy()
	exits := make(map[[2]int]bool, len(m.Exits))
	for _, e := range m.Exits {
		exits[[2]int{e.X, e.Y}] = true
	}
	for y := max(0, camY/t); y < min(m.H, (camY+h)/t+1); y++ {
		for x := max(0, camX/t); x < min(m.W, (camX+w)/t+1); x++ {
			tint := walkableTint
			switch {
			case exits[[2]int{x, y}]:
				tint = exitTint
			case m.Passable(x, y):
			case len(m.Covered) == len(m.Tiles) && m.Covered[y*m.W+x]:
				tint = coveredTint
			default:
				tint = blockedTint
			}
			px, py := float32(x*t-camX), float32(y*t-camY)
			vector.FillRect(dst, px+1, py+1, t-2, t-2, tint, false)
		}
	}
}
