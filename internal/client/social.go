//go:build js && wasm

package client

import (
	"fmt"
	"image"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"lowtide/internal/game"
	"lowtide/internal/protocol"
	"lowtide/internal/scenery"
)

func secondsLeft(now, until time.Time) int {
	return int((max(0, until.Sub(now)) + time.Second - 1) / time.Second)
}

func (c *client) riderPreview(dst *ebiten.Image, x, y int, rider protocol.Presence) {
	if dst != nil {
		sp := scenery.PersonFrame(game.RiderLook(rider.ID, rider.Appearance).Sheet, 0, 0, 0, 0)
		if tile := c.spriteTile(sp, 0); tile != nil {
			draw(dst, tile, float64(x+4), float64(y-3), .5, .5)
		}
	}
}

func (c *client) onlineMenu(dst *ebiten.Image, r image.Rectangle, y int, working bool) {
	c.button(dst, box(r.Min.X, y, 65, 22), "Refresh", action(game.ActOnline, 0), working, false)
	y += 28
	bottom := r.Max.Y
	if c.notice != "" {
		bottom -= c.menuNotice(dst, r)
	}
	rows := max(1, (bottom-y-22)/39)
	page := min(c.page, max(0, (len(c.riders)-1)/rows))
	first := rows * page
	for i := first; i < min(first+rows, len(c.riders)); i++ {
		a := c.riders[i]
		c.riderPreview(dst, r.Min.X, y, a)
		titleFont.draw(dst, r.Min.X+44, y, titleFont.fit(a.Name, r.Dx()-44), paper)
		location := game.World[a.Map].Name
		detail := fmt.Sprintf("%d badges · %s", a.Badges, location)
		smallFont.draw(dst, r.Min.X+44, y+16, smallFont.fit(detail, r.Dx()-44), mist)
		y += 39
	}
	if page > 0 || first+rows < len(c.riders) {
		c.button(dst, box(r.Min.X, bottom-21, 60, 21), "Prev", choice("page", page-1), page > 0, false)
		c.button(dst, box(r.Max.X-60, bottom-21, 60, 21), "Next", choice("page", page+1), first+rows < len(c.riders), false)
	}
}

func (c *client) riderMenu(dst *ebiten.Image, r image.Rectangle, y int, working bool) {
	if c.profile == nil {
		return
	}
	a := c.profile
	c.riderPreview(dst, r.Min.X, y, a.Presence)
	titleFont.draw(dst, r.Min.X+44, y, titleFont.fit(a.Name, r.Dx()-44), paper)
	bodyFont.draw(dst, r.Min.X+44, y+17, fmt.Sprintf("%d badges", a.Badges), mist)
	y += 40
	if c.panel == "profile" {
		bodyFont.draw(dst, r.Min.X+5, y, fmt.Sprintf("Collection: %d / %d", a.Caught, len(game.Dex)), paper)
		bodyFont.draw(dst, r.Min.X+5, y+18, fmt.Sprintf("Duels: %d wins · %d losses", a.Duels.Wins, a.Duels.Losses), paper)
		bodyFont.draw(dst, r.Min.X+5, y+36, fmt.Sprintf("%d completed", a.Duels.Completed), mist)
	} else {
		target, visible := c.actors[a.ID]
		c.button(dst, box(r.Min.X, y, r.Dx(), 26), "View trainer profile", action(game.ActProfile, int(a.ID)), working, false)
		c.button(dst, box(r.Min.X, y+30, r.Dx(), 26), "Challenge to duel", action(game.ActChallenge, int(a.ID)), working && !a.Battling && (!visible || !target.Battling), true)
		c.button(dst, box(r.Min.X, y+60, r.Dx(), 26), "Cancel", named("back"), true, false)
	}
	c.menuNotice(dst, r)
}
