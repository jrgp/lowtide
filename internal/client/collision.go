//go:build js && wasm

package client

import (
	"net/url"
	"strings"
	"syscall/js"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
	"lowtide/internal/game"
	"lowtide/internal/scenery"
)

// Developers open the game with ?collision to tint the overworld by the shared collision rule:
// green tiles are walkable, teal ones walkable behind tall scenery, red ones blocked, amber ones
// blocked under the spreading base of a prop and blue ones are exits to another map (see
// scenery.CollisionTint). Players never see it.
var collisionOverlay = func() bool {
	search := js.Global().Get("location").Get("search").String()
	query, err := url.ParseQuery(strings.TrimPrefix(search, "?"))
	return err == nil && query.Has("collision")
}()

func drawCollision(dst *ebiten.Image, s *scene, m game.Map, id, camX, camY int) {
	const t = scenery.Tile
	if s.overhang == nil {
		s.overhang = m.Overhang(id)
	}
	w, h := dst.Bounds().Dx(), dst.Bounds().Dy()
	for y := max(0, camY/t); y < min(m.H, (camY+h)/t+1); y++ {
		for x := max(0, camX/t); x < min(m.W, (camX+w)/t+1); x++ {
			px, py := float32(x*t-camX), float32(y*t-camY)
			vector.FillRect(dst, px+1, py+1, t-2, t-2, scenery.CollisionTint(m, s.overhang, x, y), false)
		}
	}
}
