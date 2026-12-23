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
	if c.said().text != "" {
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
	details := riderHeader
	if c.panel == "profile" {
		details += profileStats
	}
	info, side := riderColumns(r, y, details, c.layout.wide)
	c.riderPreview(dst, info.Min.X, y, a.Presence)
	titleFont.draw(dst, info.Min.X+44, y, titleFont.fit(a.Name, info.Dx()-44), paper)
	bodyFont.draw(dst, info.Min.X+44, y+17, fmt.Sprintf("%d badges", a.Badges), mist)
	y += riderHeader
	history := c.historyQuery(a.ID, 0, protocol.AllResults)
	if c.panel == "profile" {
		bodyFont.draw(dst, info.Min.X+5, y, fmt.Sprintf("Collection: %d / %d", a.Caught, len(game.Dex)), paper)
		lifetime := "No duels yet"
		if a.Record.Duels() > 0 {
			lifetime = fmt.Sprintf("%s · %s won", score(a.Record), percent(a.Record))
		}
		smallFont.draw(dst, info.Min.X+5, y+20, "Lifetime record", mist)
		bodyFont.draw(dst, info.Min.X+5, y+32, bodyFont.fit(lifetime, info.Dx()-10), paper)
		y = side.Min.Y
		if rec := a.Rivalry; rec != nil {
			card := box(side.Min.X, y, side.Dx(), 60)
			rect(dst, card, rim)
			rect(dst, card.Inset(1), deep)
			smallFont.draw(dst, card.Min.X+6, card.Min.Y+5, smallFont.fit("Your record against "+a.Name, card.Dx()-12), mist)
			titleFont.draw(dst, card.Min.X+6, card.Min.Y+18, score(*rec), gold)
			smallFont.paragraph(dst, box(card.Min.X+6, card.Min.Y+36, card.Dx()-12, 2*smallFont.line()), rivalryLine(*rec, a.Name), paper, 1000)
			y += 64
			c.button(dst, box(side.Min.X, y, side.Dx(), 26), "Rivalry history", history, working, true)
		} else {
			bodyFont.paragraph(dst, box(side.Min.X+5, y, side.Dx()-10, 2*bodyFont.line()), "You haven't dueled "+a.Name+" yet.", mist, 1000)
		}
	} else {
		target, visible := c.actors[a.ID]
		y = side.Min.Y
		c.button(dst, box(side.Min.X, y, side.Dx(), 26), "View trainer profile", action(game.ActProfile, int(a.ID)), working, false)
		c.button(dst, box(side.Min.X, y+30, side.Dx(), 26), "Challenge to duel", action(game.ActChallenge, int(a.ID)), working && !a.Battling && (!visible || !target.Battling), true)
		c.button(dst, box(side.Min.X, y+60, side.Dx(), 26), "Battle history", history, working, false)
		c.button(dst, box(side.Min.X, y+90, side.Dx(), 26), "Cancel", named("back"), true, false)
	}
	c.menuNotice(dst, r)
}
