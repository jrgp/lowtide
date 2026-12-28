//go:build js && wasm

package client

import (
	"fmt"

	"github.com/hajimehoshi/ebiten/v2"
	"lowtide/internal/game"
	"lowtide/internal/scenery"
)

func (c *client) appearanceMenu(dst *ebiten.Image, p *game.Player, working bool) {
	menuPanel(dst, c.layout)
	r := c.layout.menu.Inset(2)
	titleFont.draw(dst, r.Min.X+7, r.Min.Y+10, "Appearance", gold)
	c.button(dst, box(r.Max.X-57, r.Min.Y+4, 51, 24), "Back", named("back"), true, false)
	g := customizationGeometry(c.layout)
	r = g.look
	index := c.page % len(game.Looks)
	look := game.Looks[index]
	y := r.Min.Y + (r.Dy()-110)/2
	if !c.layout.wide {
		y = min(y, g.name.Min.Y-135)
	}
	x := (r.Min.X + r.Max.X) / 2
	inset(dst, box(x-39, y-12, 78, 71))
	if dst != nil {
		t := c.now.UnixMilli() / 90
		sp := scenery.PersonFrame(look.Sheet, x-16, y+18, int(t/8%4), 1+int(t%8))
		c.sprite(dst, sp, 0, 0, 0)
	}
	titleFont.center(dst, box(r.Min.X+40, y+62, r.Dx()-80, 18), look.Name, paper)
	smallFont.center(dst, box(r.Min.X, y+82, r.Dx(), 16), fmt.Sprintf("%d / %d", index+1, len(game.Looks)), mist)
	c.button(dst, box(r.Min.X+6, y+38, 48, 34), "Prev", choice("page", (index+len(game.Looks)-1)%len(game.Looks)), true, false)
	c.button(dst, box(r.Max.X-54, y+38, 48, 34), "Next", choice("page", (index+1)%len(game.Looks)), true, false)
	label := "Wear this"
	selected := game.RiderLook(p.ID, p.Appearance).ID == look.ID
	if selected {
		label = "Current look"
	}
	c.button(dst, box(x-55, min(y+106, r.Max.Y-34), 110, 28), label, action(game.ActAppearance, look.ID), working && !selected && c.images[look.Sheet] != nil, true)
	titleFont.center(dst, box(g.name.Min.X, g.name.Min.Y, g.name.Dx(), 20), titleFont.fit(p.Name, g.name.Dx()), paper)
	c.button(dst, g.edit, "Edit nickname", named("nickname"), working, false)
	c.button(dst, g.reset, "Use Discord", action(game.ActResetNickname, 0), working && !c.guest, false)
	if dst != nil {
		smallFont.paragraph(dst, g.feedback, c.nicknameFeedback, mist, 1000)
	}
}
