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

func directoryQuery(page int) command {
	return query(game.ActDirectory, 0, protocol.PageQuery{Page: page, Size: directoryPageSize})
}

func (c *client) directoryMenu(dst *ebiten.Image, r image.Rectangle, y int, working bool) {
	bottom := r.Max.Y
	if c.said().text != "" {
		bottom -= c.menuNotice(dst, r)
	}
	g := directoryGeometry(r, y, bottom, c.layout.wide)
	all := c.directory != nil
	c.button(dst, g.online, "Online", named("directory-online"), working && all, false)
	c.button(dst, g.all, "All Players", directoryQuery(0), working && !all, false)
	tab := g.online
	if all {
		tab = g.all
	}
	rect(dst, box(tab.Min.X+2, tab.Max.Y-2, tab.Dx()-4, 2), gold)
	if all {
		c.allPlayersMenu(dst, g, working)
		return
	}
	c.button(dst, g.refresh, "Refresh", action(game.ActOnline, 0), working, false)
	y += 31
	columns := 1
	if c.layout.wide {
		columns = 2
	}
	size := columns * max(1, (bottom-y-22)/onlineRowHeight)
	page := min(c.page, max(0, (len(c.riders)-1)/size))
	first := size * page
	for i, a := range c.riders[first:min(first+size, len(c.riders))] {
		row, travel := onlineRiderGeometry(r, y, i, c.layout.wide)
		c.button(dst, row, "", action(game.ActDirectoryProfile, int(a.ID)), working, false)
		c.riderPreview(dst, row.Min.X, row.Min.Y+3, a)
		badges := plural(a.Badges, "badge", "badges")
		badgeX := row.Max.X - 5 - smallFont.width(badges)
		titleFont.draw(dst, row.Min.X+44, row.Min.Y+2, titleFont.fit(a.Name, badgeX-row.Min.X-49), paper)
		smallFont.draw(dst, badgeX, row.Min.Y+4, badges, mist)
		smallFont.draw(dst, row.Min.X+44, row.Min.Y+18, smallFont.fit(c.riderLocation(a), row.Dx()-48), mist)
		if a.ID != c.p.ID {
			c.riderTravel(dst, travel, a.ID, working)
		}
	}
	if page > 0 || first+size < len(c.riders) {
		c.button(dst, box(r.Min.X, bottom-21, 60, 21), "Prev", choice("page", page-1), page > 0, false)
		c.button(dst, box(r.Max.X-60, bottom-21, 60, 21), "Next", choice("page", page+1), first+size < len(c.riders), false)
	}
}

func (c *client) riderLocation(a protocol.Presence) string {
	if live, ok := c.actors[a.ID]; ok {
		a.Map = live.target.Map
	}
	if a.ID == c.p.ID {
		a.Map = c.p.Pos.Map
	}
	return game.World[a.Map].Name
}

func (c *client) riderTravel(dst *ebiten.Image, r image.Rectangle, id int64, working bool) {
	if c.p.CanFly() {
		c.button(dst, r, "Fast Travel to Player", action(game.ActTravelPlayer, int(id)), working, true)
	} else {
		smallFont.center(dst, r, smallFont.fit("Needs Flying in party", r.Dx()), mist)
	}
}

func (c *client) allPlayersMenu(dst *ebiten.Image, g directoryLayout, working bool) {
	list := c.directory
	c.button(dst, g.refresh, "Refresh", directoryQuery(0), working, false)
	for i, rider := range list.Riders[:min(len(list.Riders), len(g.rows))] {
		row := g.rows[i]
		c.button(dst, row, "", action(game.ActDirectoryProfile, int(rider.ID)), working, false)
		c.riderPreview(dst, row.Min.X+1, row.Min.Y+3, rider)
		x := row.Min.X + 44
		room := row.Max.X - x - 5
		status, tint := "Offline", mist
		if rider.Online {
			status, tint = "Online", leaf
		}
		w := smallFont.width(status)
		titleFont.draw(dst, x, row.Min.Y+3, titleFont.fit(rider.Name, room-w-5), paper)
		smallFont.draw(dst, row.Max.X-5-w, row.Min.Y+5, status, tint)
		detail := lastSeenText(rider.LastSeen, c.now)
		if rider.Online {
			detail = c.riderLocation(rider)
		}
		smallFont.draw(dst, x, row.Min.Y+20, smallFont.fit(detail, room), mist)
	}
	if len(list.Riders) == 0 {
		bodyFont.draw(dst, g.rows[0].Min.X, g.rows[0].Min.Y+3, "No riders on this page.", mist)
	}
	page := list.Query.Page
	c.button(dst, g.prev, "« Prev", directoryQuery(page-1), working && page > 0, false)
	bodyFont.center(dst, g.page, fmt.Sprintf("Page %d", page+1), mist)
	c.button(dst, g.next, "Next »", directoryQuery(page+1), working && list.More, false)
}

func (c *client) riderMenu(dst *ebiten.Image, r image.Rectangle, y int, working bool) {
	if c.profile == nil {
		return
	}
	a := c.profile
	header := riderHeader
	if c.panel == "profile" {
		header = profileHeader
	}
	details := header
	if c.panel == "profile" {
		details += profileStats
	}
	info, side := riderColumns(r, y, details, c.layout.wide)
	c.riderPreview(dst, info.Min.X, y, a.Presence)
	titleFont.draw(dst, info.Min.X+44, y, titleFont.fit(a.Name, info.Dx()-44), paper)
	bodyFont.draw(dst, info.Min.X+44, y+17, plural(a.Badges, "badge", "badges"), mist)
	if a.Online && c.panel == "profile" {
		smallFont.draw(dst, info.Min.X+44, y+33, smallFont.fit(c.riderLocation(a.Presence), info.Dx()-44), mist)
	}
	y += header
	history := c.historyQuery(a.ID, 0, protocol.AllResults)
	if c.panel == "profile" {
		bodyFont.draw(dst, info.Min.X+5, y, plural(a.Places, "place explored", "places explored"), paper)
		bodyFont.draw(dst, info.Min.X+5, y+15, fmt.Sprintf("Collection: %d / %d", a.Caught, len(game.Dex)), paper)
		smallFont.draw(dst, info.Min.X+5, y+28, fmt.Sprintf("%d species seen", a.Seen), mist)
		lifetime := "No duels yet"
		if a.Record.Duels() > 0 {
			lifetime = fmt.Sprintf("%s · %s won", score(a.Record), percent(a.Record))
		}
		smallFont.draw(dst, info.Min.X+5, y+40, "Lifetime record", mist)
		bodyFont.draw(dst, info.Min.X+5, y+50, bodyFont.fit(lifetime, info.Dx()-10), paper)
		y = side.Min.Y
		if a.Online && a.ID != c.p.ID {
			c.riderTravel(dst, profileTravel(side), a.ID, working)
			y += 28
		}
		if rec := a.Rivalry; rec != nil {
			card := box(side.Min.X, y, side.Dx(), 60)
			rect(dst, card, rim)
			rect(dst, card.Inset(1), deep)
			smallFont.draw(dst, card.Min.X+6, card.Min.Y+5, smallFont.fit("Your record against "+a.Name, card.Dx()-12), mist)
			titleFont.draw(dst, card.Min.X+6, card.Min.Y+18, score(*rec), gold)
			smallFont.paragraph(dst, box(card.Min.X+6, card.Min.Y+36, card.Dx()-12, 2*smallFont.line()), rivalryLine(*rec, a.Name), paper, 1000)
			y += 64
			c.button(dst, box(side.Min.X, y, side.Dx(), 26), "Rivalry history", history, working, true)
		} else if a.ID != c.p.ID {
			bodyFont.paragraph(dst, box(side.Min.X+5, y, side.Dx()-10, 2*bodyFont.line()), "You haven't dueled "+a.Name+" yet.", mist, 1000)
		}
	} else {
		target, visible := c.actors[a.ID]
		free := working && !a.Battling && (!visible || !target.Battling)
		b := riderActions(side)
		c.button(dst, b[0], riderActionLabels[0], action(game.ActProfile, int(a.ID)), working, false)
		c.button(dst, b[1], riderActionLabels[1], action(game.ActChallenge, int(a.ID)), free, true)
		c.button(dst, b[2], riderActionLabels[2], action(game.ActTrade, int(a.ID)), free, true)
		c.button(dst, b[3], riderActionLabels[3], history, working, false)
		c.button(dst, b[4], riderActionLabels[4], named("back"), true, false)
	}
	c.menuNotice(dst, r)
}
