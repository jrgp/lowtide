//go:build js && wasm

package client

import (
	"fmt"
	"image"
	"image/color"
	"slices"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

const (
	rivalRowH   = 34
	historyRowH = 30
	navH        = 24
)

func query(op, arg int, q protocol.PageQuery) command {
	return command{op: op, arg: arg, turn: q.Turn()}
}

func resultTint(result int) color.RGBA {
	switch result {
	case game.DuelWon:
		return leaf
	case game.DuelLost:
		return ember
	}
	return mist
}

// chip is a small result square with its letter.
func chip(dst *ebiten.Image, x, y, result int) {
	r := box(x, y, 13, 13)
	rounded(dst, r, ink)
	rounded(dst, r.Inset(1), resultTint(result))
	smallFont.center(dst, r, resultMark(result), ink)
}

func chips(dst *ebiten.Image, x, y int, results []int) {
	for i, result := range results {
		chip(dst, x+i*15, y, result)
	}
}

// winBar splits a bar into wins, draws and losses.
func winBar(dst *ebiten.Image, r image.Rectangle, rec game.DuelRecord) {
	rounded(dst, r, ink)
	inside := r.Inset(1)
	n := max(1, rec.Duels())
	x := inside.Min.X
	for _, part := range []struct {
		count int
		tint  color.RGBA
	}{{rec.Wins, leaf}, {rec.Draws, mist}, {rec.Losses, ember}} {
		w := inside.Dx() * part.count / n
		rect(dst, box(x, inside.Min.Y, w, inside.Dy()), part.tint)
		x += w
	}
}

// menuArea is the content area below a menu's title row.
func (c *client) menuArea() (image.Rectangle, int) {
	r := c.layout.menu.Inset(7)
	return r, r.Min.Y + 29
}

func (c *client) recordAreas(r image.Rectangle, y int) (summary, list image.Rectangle) {
	if c.layout.wide {
		half := (r.Dx() - 10) / 2
		return box(r.Min.X, y, half, r.Max.Y-y), box(r.Max.X-half, y-2, half, r.Max.Y-y+2)
	}
	return box(r.Min.X, y, r.Dx(), 112), box(r.Min.X, y+116, r.Dx(), r.Max.Y-y-116)
}

func (c *client) historyAreas(r image.Rectangle, y int, rivalry bool) (header, list image.Rectangle) {
	if !rivalry {
		return image.Rectangle{}, box(r.Min.X, y, r.Dx(), r.Max.Y-y)
	}
	if c.layout.wide {
		half := (r.Dx() - 10) / 2
		return box(r.Min.X, y, half, r.Max.Y-y), box(r.Max.X-half, y-2, half, r.Max.Y-y+2)
	}
	return box(r.Min.X, y, r.Dx(), 104), box(r.Min.X, y+106, r.Dx(), r.Max.Y-y-106)
}

func listRows(list image.Rectangle, rowH int) int {
	return max(1, min(protocol.MaxPageSize, (list.Dy()-24-navH)/rowH))
}

// recordsQuery asks for a page of the rider's own record and rivals.
func (c *client) recordsQuery(page, order int) command {
	r, y := c.menuArea()
	_, list := c.recordAreas(r, y)
	return query(game.ActRecords, 0, protocol.PageQuery{Page: page, Size: listRows(list, rivalRowH), Option: order})
}

// historyQuery asks for a page of duels, against one rival or (rival 0) everyone.
func (c *client) historyQuery(rival int64, page, filter int) command {
	r, y := c.menuArea()
	_, list := c.historyAreas(r, y, rival != 0)
	return query(game.ActHistory, int(rival), protocol.PageQuery{Page: page, Size: listRows(list, historyRowH), Option: filter})
}

// recordMenu is the rider's Trainer Battle Record: lifetime totals and every opponent.
func (c *client) recordMenu(dst *ebiten.Image, p *game.Player, r image.Rectangle, y int, working bool) {
	page := c.records
	if page == nil {
		return
	}
	summary, list := c.recordAreas(r, y)
	rec := page.Record
	total := rec.Totals(page.Earlier)
	s := summary
	y = s.Min.Y
	if total.Duels() == 0 {
		bodyFont.paragraph(dst, box(s.Min.X, y, s.Dx(), 4*bodyFont.line()),
			"No duels yet. Tap a nearby rider and challenge them to a friendly duel.", mist, 1000)
	} else {
		titleFont.draw(dst, s.Min.X, y, plural(total.Duels(), "duel", "duels"), paper)
		won := percent(total) + " won"
		bodyFont.draw(dst, s.Max.X-bodyFont.width(won), y+1, won, gold)
		winBar(dst, box(s.Min.X, y+19, s.Dx(), 7), total)
		counts := fmt.Sprintf("%s · %s · %s", plural(total.Wins, "win", "wins"), plural(total.Losses, "loss", "losses"), plural(total.Draws, "draw", "draws"))
		smallFont.draw(dst, s.Min.X, y+29, smallFont.fit(counts, s.Dx()), mist)
		half := s.Dx() / 2
		stat := func(x, y int, label, value string) {
			smallFont.draw(dst, x, y+bodyFont.ascent-smallFont.ascent, label, mist)
			bodyFont.draw(dst, x+smallFont.width(label)+5, y, value, paper)
		}
		stat(s.Min.X, y+43, "Streak", streakText(rec.Streak))
		stat(s.Min.X+half, y+43, "Best", plural(rec.BestStreak, "win", "wins"))
		stat(s.Min.X, y+59, "Rivals", fmt.Sprint(rec.Opponents))
		stat(s.Min.X+half, y+59, "Duel XP", fmt.Sprint(rec.XP))
		if len(rec.Recent) > 0 {
			label := "Latest"
			smallFont.draw(dst, s.Min.X, y+79, label, mist)
			chips(dst, s.Min.X+smallFont.width(label)+6, y+77, rec.Recent)
		}
		if page.Earlier.Completed > 0 {
			note := fmt.Sprintf("Totals include %s from before battle history began.", plural(page.Earlier.Completed, "duel", "duels"))
			smallFont.paragraph(dst, box(s.Min.X, y+94, s.Dx(), 2*smallFont.line()), note, mist, 1000)
		}
	}

	l := list
	titleFont.draw(dst, l.Min.X, l.Min.Y+2, "Rivals", gold)
	for i, tab := range rivalTabs(l, uiFonts) {
		c.button(dst, tab, rivalOrders[i], c.recordsQuery(0, i), working, page.Query.Option == i)
	}
	rows := listRows(l, rivalRowH)
	y = l.Min.Y + 24
	for _, rival := range page.Rivals[:min(rows, len(page.Rivals))] {
		row := box(l.Min.X, y, l.Dx(), rivalRowH-2)
		c.button(dst, row, "", c.historyQuery(rival.ID, 0, protocol.AllResults), working, false)
		c.riderPreview(dst, row.Min.X, row.Min.Y+2, protocol.Presence{ID: rival.ID, Appearance: rival.Appearance})
		x := row.Min.X + 36
		right := day(rival.Record.Last, c.now)
		bodyFont.draw(dst, x, row.Min.Y+2, bodyFont.fit(rival.Name, row.Max.X-x-smallFont.width(right)-12), paper)
		smallFont.draw(dst, row.Max.X-6-smallFont.width(right), row.Min.Y+4, right, mist)
		detail := score(rival.Record) + " · " + fmt.Sprintf("%.0f%%", 100*rival.Record.WinRate())
		smallFont.draw(dst, x, row.Min.Y+17, smallFont.fit(detail, row.Max.X-x-40), mist)
		if streak := rival.Record.Streak; streak != 0 {
			mark := fmt.Sprintf("%s%d", resultMark(min(1, max(-1, streak))), max(streak, -streak))
			smallFont.draw(dst, row.Max.X-6-smallFont.width(mark), row.Min.Y+17, mark, resultTint(min(1, max(-1, streak))))
		}
		y += rivalRowH
	}
	if len(page.Rivals) == 0 && total.Duels() > 0 {
		bodyFont.draw(dst, l.Min.X, y+2, "Recorded rivals appear here.", mist)
	}
	nav := box(l.Min.X, l.Max.Y-navH+2, l.Dx(), navH-2)
	q := page.Query
	c.button(dst, box(nav.Min.X, nav.Min.Y, 52, nav.Dy()), "« Prev", c.recordsQuery(q.Page-1, q.Option), working && q.Page > 0, false)
	c.button(dst, box(nav.Min.X+56, nav.Min.Y, nav.Dx()-112, nav.Dy()), "All duels", c.historyQuery(0, 0, protocol.AllResults), working && rec.Duels() > 0, false)
	c.button(dst, box(nav.Max.X-52, nav.Min.Y, 52, nav.Dy()), "Next »", c.recordsQuery(q.Page+1, q.Option), working && page.More, false)
	if c.said().text != "" {
		c.menuNotice(dst, box(r.Min.X, r.Min.Y, r.Dx(), nav.Min.Y-r.Min.Y-2))
	}
}

// historyMenu lists duels, with the head-to-head record when they're against one rival.
func (c *client) historyMenu(dst *ebiten.Image, p *game.Player, r image.Rectangle, y int, working bool) {
	page := c.history
	if page == nil {
		return
	}
	var rivalID int64
	header, list := c.historyAreas(r, y, page.Rival != nil)
	if rival := page.Rival; rival != nil {
		rivalID = rival.ID
		c.rivalryHeader(dst, p, rival, header)
	}
	l := list
	q := page.Query
	w := (l.Dx() - 6) / 4
	for i, label := range []string{"All", "Wins", "Losses", "Draws"} {
		c.button(dst, box(l.Min.X+i*(w+2), l.Min.Y, w, 20), label, c.historyQuery(rivalID, 0, i), working, q.Option == i)
	}
	y = l.Min.Y + 24
	rows := listRows(l, historyRowH)
	for _, e := range page.Duels[:min(rows, len(page.Duels))] {
		row := box(l.Min.X, y, l.Dx(), historyRowH-2)
		c.button(dst, row, "", query(game.ActDuelDetail, int(e.ID), protocol.PageQuery{}), working, false)
		chip(dst, row.Min.X+5, row.Min.Y+7, e.Result)
		x := row.Min.X + 24
		when := day(e.Finished, c.now)
		title := game.DuelResultText(e.Result) + " · " + game.DuelEndText(e.Reason)
		bodyFont.draw(dst, x, row.Min.Y+1, bodyFont.fit(title, row.Max.X-x-smallFont.width(when)-12), paper)
		smallFont.draw(dst, row.Max.X-6-smallFont.width(when), row.Min.Y+3, when, mist)
		detail := fmt.Sprintf("%s · %s", plural(e.Turns, "turn", "turns"), duration(e.Finished-e.Started))
		if page.Rival == nil {
			detail = "vs " + e.OpponentName + " · " + detail
		}
		if e.XP > 0 {
			detail += fmt.Sprintf(" · +%d XP", e.XP)
		}
		smallFont.draw(dst, x, row.Min.Y+15, smallFont.fit(detail, row.Max.X-x-6), mist)
		y += historyRowH
	}
	if len(page.Duels) == 0 {
		empty := "No duels yet."
		if q.Option != protocol.AllResults {
			empty = "No duels match."
		}
		bodyFont.draw(dst, l.Min.X, y+2, empty, mist)
	}
	nav := box(l.Min.X, l.Max.Y-navH+2, l.Dx(), navH-2)
	c.button(dst, box(nav.Min.X, nav.Min.Y, 60, nav.Dy()), "« Prev", c.historyQuery(rivalID, q.Page-1, q.Option), working && q.Page > 0, false)
	c.button(dst, box(nav.Max.X-60, nav.Min.Y, 60, nav.Dy()), "Next »", c.historyQuery(rivalID, q.Page+1, q.Option), working && page.More, false)
	if rivalID != 0 {
		c.button(dst, box(nav.Min.X+64, nav.Min.Y, nav.Dx()-128, nav.Dy()), "Rematch", action(game.ActChallenge, int(rivalID)), working, true)
	}
	if c.said().text != "" {
		c.menuNotice(dst, box(r.Min.X, r.Min.Y, r.Dx(), nav.Min.Y-r.Min.Y-2))
	}
}

func (c *client) rivalryHeader(dst *ebiten.Image, p *game.Player, rival *game.Rival, h image.Rectangle) {
	rec := rival.Record
	y := h.Min.Y
	c.riderPreview(dst, h.Min.X, y, protocol.Presence{ID: p.ID, Appearance: p.Appearance})
	c.riderPreview(dst, h.Max.X-40, y, protocol.Presence{ID: rival.ID, Appearance: rival.Appearance})
	mid := box(h.Min.X+38, y, h.Dx()-76, 18)
	titleFont.center(dst, mid, titleFont.fit(p.Name+" vs "+rival.Name, mid.Dx()), paper)
	center := func(y int, f *typeface, s string, tint color.RGBA) {
		f.center(dst, box(h.Min.X, y, h.Dx(), f.line()), f.fit(s, h.Dx()), tint)
	}
	if rec.Duels() == 0 {
		center(y+20, smallFont, "No duels yet", mist)
		center(y+40, bodyFont, "Challenge "+rival.Name+" to begin a rivalry.", mist)
		return
	}
	center(y+19, smallFont, "Rivalry since "+month(rec.First), mist)
	center(y+36, titleFont, fmt.Sprintf("%d – %d", rec.Wins, rec.Losses), gold)
	line := fmt.Sprintf("%s · %s won", plural(rec.Duels(), "duel", "duels"), percent(rec))
	if rec.Draws > 0 {
		line += " · " + plural(rec.Draws, "draw", "draws")
	}
	center(y+55, smallFont, line, paper)
	center(y+68, smallFont, fmt.Sprintf("Streak: %s · Best: %s · Last %s", streakText(rec.Streak),
		plural(rec.BestStreak, "win", "wins"), day(rec.Last, c.now)), mist)
	recent := slices.Clone(rec.Recent)
	slices.Reverse(recent)
	label := "Last " + fmt.Sprint(len(recent))
	width := smallFont.width(label) + 6 + 15*len(recent)
	x := h.Min.X + (h.Dx()-width)/2
	smallFont.draw(dst, x, y+87, label, mist)
	chips(dst, x+smallFont.width(label)+6, y+85, recent)
}

// duelMenu shows one recorded duel with both teams as they entered it.
func (c *client) duelMenu(dst *ebiten.Image, r image.Rectangle, y int) {
	d := c.detail
	if d == nil {
		return
	}
	chip(dst, r.Min.X, y+2, d.Result)
	titleFont.draw(dst, r.Min.X+18, y, titleFont.fit(game.DuelResultText(d.Result)+" vs "+d.OpponentName, r.Dx()-18), resultTint(d.Result))
	when := game.DuelEndText(d.Reason) + " · " + day(d.Finished, c.now) + " · " + clock(d.Finished)
	smallFont.draw(dst, r.Min.X, y+19, smallFont.fit(when, r.Dx()), mist)
	smallFont.draw(dst, r.Min.X, y+31, fmt.Sprintf("%s · %s", duration(d.Finished-d.Started), plural(d.Turns, "turn", "turns")), mist)
	y += 47
	names := [2]string{"Your team", d.OpponentName + "'s team"}
	cols := [2]image.Rectangle{box(r.Min.X, y, r.Dx(), 0), box(r.Min.X, y+74, r.Dx(), 0)}
	if c.layout.wide {
		half := (r.Dx() - 10) / 2
		cols = [2]image.Rectangle{box(r.Min.X, y, half, 0), box(r.Max.X-half, y, half, 0)}
	}
	for side, s := range d.Sides {
		col := cols[side]
		head := fmt.Sprintf("%s · defeated %d · +%d XP", names[side], s.Defeated, s.XP)
		smallFont.draw(dst, col.Min.X, col.Min.Y, smallFont.fit(head, col.Dx()), gold)
		for i, m := range s.Team {
			c.teamCard(dst, box(col.Min.X+i*36, col.Min.Y+13, 34, 54), side*10+i, m)
		}
	}
	// Tapping a card shows the moves it entered the duel with.
	if c.selected >= 0 && c.selected/10 < 2 && c.selected%10 < len(d.Sides[c.selected/10].Team) {
		m := d.Sides[c.selected/10].Team[c.selected%10]
		var moves []string
		for _, id := range m.Moves {
			moves = append(moves, game.Moves[id].Name)
		}
		status := "Benched"
		if m.Fainted {
			status = "Knocked out"
		} else if m.Fought {
			status = "Fought"
		}
		text := fmt.Sprintf("%s Lv%d · %s · %s", game.Dex[m.Species].Name, m.Level, status, strings.Join(moves, ", "))
		bottom := cols[1].Min.Y + 70
		if c.layout.wide {
			bottom = cols[0].Min.Y + 70
		}
		smallFont.paragraph(dst, box(r.Min.X, bottom, r.Dx(), 2*smallFont.line()), text, paper, 1000)
	} else {
		bottom := cols[1].Min.Y + 70
		if c.layout.wide {
			bottom = cols[0].Min.Y + 70
		}
		smallFont.draw(dst, r.Min.X, bottom, "Tap a monster to see its moves.", mist)
	}
}

// teamCard is a monster as it entered a duel: sprite, level and XP earned.
func (c *client) teamCard(dst *ebiten.Image, r image.Rectangle, id int, m game.TeamMember) {
	c.button(dst, r, "", choice("select", id), true, c.selected == id)
	if dst == nil {
		return
	}
	c.beast(dst, m.Species, float64(r.Min.X+3), float64(r.Min.Y+1), .43, 0, false)
	if m.Fainted {
		rect(dst, box(r.Min.X+2, r.Min.Y+1, r.Dx()-4, 25), color.NRGBA{9, 27, 34, 150})
	}
	fg, dim := paper, mist
	if c.selected == id {
		fg, dim = ink, deep
	}
	level := fmt.Sprintf("Lv%d", m.Level)
	if m.Reached > 0 {
		level = fmt.Sprintf("%d→%d", m.Level, m.Reached)
	}
	smallFont.center(dst, box(r.Min.X, r.Min.Y+26, r.Dx(), 12), smallFont.fit(level, r.Dx()-2), fg)
	switch {
	case m.XP > 0:
		smallFont.center(dst, box(r.Min.X, r.Min.Y+38, r.Dx(), 12), fmt.Sprintf("+%d", m.XP), leaf)
	case m.Fainted:
		smallFont.center(dst, box(r.Min.X, r.Min.Y+38, r.Dx(), 12), "KO", ember)
	case !m.Fought:
		smallFont.center(dst, box(r.Min.X, r.Min.Y+38, r.Dx(), 12), "—", dim)
	}
}

func duelHeadline(s *game.DuelSummary) string {
	switch s.Result {
	case game.DuelWon:
		return "You defeated " + s.Opponent + "!"
	case game.DuelLost:
		return s.Opponent + " won the duel."
	}
	return "You and " + s.Opponent + " drew."
}

// duelResultMenu is the results screen after a casual duel: the outcome, the updated
// records and what each monster earned.
func (c *client) duelResultMenu(dst *ebiten.Image, p *game.Player, r image.Rectangle, y int, working bool) {
	s := c.duelResult
	if s == nil {
		return
	}
	titleFont.draw(dst, r.Min.X, y, titleFont.fit(duelHeadline(s), r.Dx()), resultTint(s.Result))
	y += titleFont.line() + 1
	if text, ok := endings[s.Reason]; ok {
		smallFont.draw(dst, r.Min.X, y, smallFont.fit(text, r.Dx()), mist)
		y += smallFont.line() + 1
	}
	line := func(text string, tint color.RGBA) {
		lines := bodyFont.wrap(text, r.Dx())
		bodyFont.paragraph(dst, box(r.Min.X, y, r.Dx(), len(lines)*bodyFont.line()+2), text, tint, 1000)
		y += len(lines)*bodyFont.line() + 2
	}
	if rec := s.Rivalry; rec != nil {
		line(fmt.Sprintf("Head-to-head: %s", score(*rec)), gold)
		line(rivalryLine(*rec, s.Opponent), paper)
	}
	if rec := s.Lifetime; rec != nil {
		line("Lifetime record: "+score(*rec), mist)
	}
	y += 4
	total, bonus := 0, 0
	for _, reward := range s.Rewards {
		total += reward.XP
		bonus += reward.StreakXP
	}
	if total > 0 {
		xp := fmt.Sprintf("Your team earned %d XP.", total)
		if bonus != 0 {
			xp = fmt.Sprintf("%d XP (+%d streak bonus)", total, bonus)
		}
		line(xp, leaf)
	} else {
		line("No XP this time. Knock out an opposing monster to earn some.", mist)
	}
	bottom := r.Max.Y - 30
	_, _, lesson := p.NextLesson()
	pending := false
	for _, reward := range s.Rewards {
		pending = pending || reward.Pending
	}
	if pending && lesson {
		bottom -= 28
		c.button(dst, box(r.Min.X, bottom+2, r.Dx(), 24), "Learn new moves", named("lessons"), true, false)
	}
	for _, reward := range s.Rewards {
		if y+30 > bottom {
			break
		}
		y = c.rewardRow(dst, r, y+2, reward)
	}
	w := (r.Dx() - 8) / 3
	c.button(dst, box(r.Min.X, r.Max.Y-26, w, 26), "Rematch", action(game.ActChallenge, int(s.OpponentID)), working, true)
	c.button(dst, box(r.Min.X+w+4, r.Max.Y-26, w, 26), "Rivalry", c.historyQuery(s.OpponentID, 0, protocol.AllResults), working, false)
	c.button(dst, box(r.Max.X-w, r.Max.Y-26, w, 26), "Done", named("back"), true, false)
	if c.said().text != "" {
		c.menuNotice(dst, box(r.Min.X, r.Min.Y, r.Dx(), bottom-r.Min.Y))
	}
}

var endings = map[string]string{
	game.EndForfeit:    "Duel forfeited.",
	game.EndDisconnect: "A rider didn't reconnect in time.",
	game.EndTimeout:    "Turn time expired.",
}

// rewardRow shows one monster's XP, any level gained and any move learned.
func (c *client) rewardRow(dst *ebiten.Image, r image.Rectangle, y int, reward game.DuelReward) int {
	if dst != nil {
		c.beast(dst, reward.Species, float64(r.Min.X), float64(y-4), .43, 0, false)
	}
	name := game.Dex[reward.Species].Name
	bodyFont.draw(dst, r.Min.X+31, y, name, paper)
	xp := fmt.Sprintf("+%d XP", reward.XP)
	bodyFont.draw(dst, r.Max.X-bodyFont.width(xp), y, xp, gold)
	detail := fmt.Sprintf("Lv %d", reward.Level)
	tint := mist
	if reward.Reached > reward.Level {
		detail = fmt.Sprintf("Level up! Lv %d → %d", reward.Level, reward.Reached)
		tint = leaf
	}
	var moves []string
	for _, id := range reward.Learned {
		moves = append(moves, "learned "+game.Moves[id].Name)
	}
	if reward.Pending {
		moves = append(moves, "new move to learn")
	}
	if len(moves) > 0 {
		detail += " · " + strings.Join(moves, ", ")
	}
	smallFont.draw(dst, r.Min.X+31, y+bodyFont.line(), smallFont.fit(detail, r.Dx()-31), tint)
	return y + bodyFont.line() + smallFont.line() + 4
}
