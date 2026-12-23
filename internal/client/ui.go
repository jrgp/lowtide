//go:build js && wasm

package client

import (
	"cmp"
	"fmt"
	"image"
	"image/color"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

var (
	ink   = color.RGBA{16, 29, 38, 255}
	deep  = color.RGBA{23, 41, 50, 255}
	plate = color.RGBA{37, 58, 65, 255}
	tile  = color.RGBA{52, 79, 83, 255}
	rim   = color.RGBA{87, 128, 119, 255}
	paper = color.RGBA{255, 236, 208, 255}
	mist  = color.RGBA{170, 201, 188, 255}
	gold  = color.RGBA{245, 188, 121, 255}
	leaf  = color.RGBA{135, 205, 151, 255}
	ember = color.RGBA{231, 138, 108, 255}
)

type layout struct {
	bounds, scene, dialogue, controls, menu image.Rectangle
	wide                                    bool
}

func box(x, y, w, h int) image.Rectangle { return image.Rect(x, y, x+w, y+h) }

func (c *client) Layout(w, h int) (int, int) {
	lenW, lenH := 240, min(600, max(340, h*240/max(1, w)))
	wide := w > h
	if wide {
		lenW, lenH = min(535, max(425, w*240/max(1, h))), 240
	}
	if c.layout.bounds.Size() != image.Pt(lenW, lenH) {
		c.input.reset()
		if wide {
			// Keep the playfield at handheld resolution and leave the right hand free.
			side := lenW - 164
			c.layout = layout{box(0, 0, lenW, lenH), box(8, 29, side-14, 202),
				box(side, 29, 156, 72), box(side, 106, 156, 125), box(8, 28, lenW-16, 204), true}
		} else {
			c.layout = layout{box(0, 0, lenW, lenH), box(6, 28, 228, lenH-219),
				box(6, lenH-186, 228, 70), box(6, lenH-111, 228, 103),
				box(6, 28, 228, lenH-36), false}
		}
	}
	return lenW * uiScale, lenH * uiScale
}

func rect(dst *ebiten.Image, r image.Rectangle, tint color.Color) {
	if dst != nil && !r.Empty() {
		vector.FillRect(dst, float32(r.Min.X), float32(r.Min.Y), float32(r.Dx()), float32(r.Dy()), tint, false)
	}
}

func panel(dst *ebiten.Image, r image.Rectangle) {
	rect(dst, r, rim)
	rect(dst, r.Inset(1), ink)
	rect(dst, r.Inset(2), plate)
}

func named(name string) command           { return command{name: name} }
func action(op, arg int) command          { return command{op: op, arg: arg} }
func choice(name string, arg int) command { return command{name: name, arg: arg} }

func (c *client) button(dst *ebiten.Image, r image.Rectangle, label string, cmd command, enabled, primary bool) {
	b := button{r, cmd}
	i := &c.input
	if dst == nil {
		if enabled {
			i.buttons = append(i.buttons, b)
		}
		return
	}
	active := enabled && (i.pressed(b) || (cmd.op == game.ActMove && cmd.arg == i.dir))
	focused := enabled && i.focus >= 0 && i.focus < len(i.buttons) && i.buttons[i.focus] == b
	bg, fg, edge := tile, paper, rim
	if primary {
		bg, fg = gold, ink
	}
	if active {
		bg, fg = leaf, ink
	}
	if !enabled {
		bg, fg, edge = deep, mist, tile
	}
	if focused {
		edge = gold
	}
	rect(dst, r, edge)
	rect(dst, box(r.Min.X+1, r.Min.Y+1, r.Dx()-2, r.Dy()-2), ink)
	h := r.Dy() - 3
	if active {
		r = r.Add(image.Pt(0, 1))
		h--
	}
	rect(dst, box(r.Min.X+2, r.Min.Y+1, r.Dx()-4, h), bg)
	bodyFont.center(dst, r, bodyFont.fit(label, r.Dx()-8), fg)
}

func gauge(dst *ebiten.Image, r image.Rectangle, value, total int, tint color.RGBA) {
	rect(dst, r, ink)
	inside := r.Inset(1)
	w := inside.Dx() * min(total, max(0, value)) / max(1, total)
	rect(dst, box(inside.Min.X, inside.Min.Y, w, inside.Dy()), tint)
}

func (c *client) interfaceAt(dst *ebiten.Image) {
	l := c.layout
	p := c.view.shown
	w := l.bounds.Dx()
	working := c.wire != nil && c.awaiting.IsZero() && c.ready(p)
	s, movingScene := c.view.current()
	rect(dst, box(0, 0, w, 24), plate)
	rect(dst, box(0, 23, w, 1), rim)
	logoFont.center(dst, box(8, 0, logoFont.width("LOWTIDE"), 24), "LOWTIDE", gold)
	dot := ember
	if c.wire != nil {
		dot = leaf
	}
	status := w - 132
	rect(dst, box(status, 10, 4, 4), dot)
	connection := c.connection
	if c.wire != nil {
		connection = fmt.Sprintf("Online: %d", c.online)
	}
	smallFont.draw(dst, status+8, (24-smallFont.line())/2, connection, mist)
	if c.wire != nil && l.wide {
		area := "The Coastal League"
		if p != nil && len(p.Party) > 0 {
			area = p.Name
		}
		smallFont.center(dst, box(118, 0, smallFont.width(area), 24), area, mist)
	}
	sound := "Sound"
	if c.muted {
		sound = "Muted"
	}
	c.button(dst, box(w-52, 2, 48, 20), sound, named("mute"), true, false)

	if p != nil && c.panel == "appearance" && p.Battle == nil && !movingScene {
		c.appearanceMenu(dst, p, working)
		return
	}
	if p == nil || len(p.Party) == 0 {
		c.starters(dst, p, working)
		return
	}
	if c.panel == "atlas" && !movingScene && p.Battle == nil {
		if dst == nil {
			c.atlasMenu(nil)
			return
		}
		defer c.drawAtlas(dst)
	}
	if c.panel != "" && c.panel != "atlas" && !movingScene && p.Battle == nil && c.invite == nil {
		c.menu(dst, p, working)
		return
	}
	panel(dst, l.dialogue)
	panel(dst, l.controls)
	if movingScene {
		c.transitionUI(dst, s)
		return
	}
	if p.Battle != nil {
		c.battleMenu(dst, p, working)
		return
	}
	if dst != nil {
		if m, ok := c.maps[p.Pos.Map]; ok {
			label := titleFont.fit(m.Name, l.scene.Dx()-22)
			r := box(l.scene.Min.X+5, l.scene.Min.Y+5, titleFont.width(label)+12, 19)
			rect(dst, r, plate)
			rect(dst, box(r.Min.X, r.Max.Y-1, r.Dx(), 1), rim)
			titleFont.center(dst, r, label, paper)
		}
	}
	if c.invite != nil {
		i := c.invite
		title := fmt.Sprintf("Duel challenge · %ds", secondsLeft(c.now, c.inviteUntil))
		r := l.controls.Inset(6)
		if i.Outgoing {
			c.dialog(dst, title, "Waiting for "+i.Rider.Name+" to answer.", 1000)
			c.button(dst, box(r.Min.X, r.Min.Y+12, r.Dx(), 30), "Cancel challenge", action(game.ActCancelInvite, int(i.Rider.ID)), working, false)
		} else {
			c.dialog(dst, title, i.Rider.Name+" wants a friendly duel.", 1000)
			c.button(dst, box(r.Min.X, r.Min.Y+12, r.Dx(), 30), "Accept duel", action(game.ActAccept, int(i.Rider.ID)), working, true)
			c.button(dst, box(r.Min.X, r.Min.Y+48, r.Dx(), 30), "Decline", action(game.ActDecline, int(i.Rider.ID)), working, false)
		}
		return
	}
	message := "Tall grass hides wild monsters."
	if m, ok := c.maps[p.Pos.Map]; ok {
		message = m.Subtitle + "."
	}
	if c.notice != "" {
		chunk, more := c.noticeChunk()
		c.dialog(dst, p.Name, chunk, c.letters(c.now.Sub(c.noticeAt)))
		if more {
			r := l.dialogue
			c.button(dst, box(r.Max.X-31, r.Min.Y+4, 26, 18), "»", named("read"), true, false)
		}
	} else {
		c.dialog(dst, p.Name, message, 1000)
	}
	if dst == nil && working && c.panel == "" {
		for _, t := range c.tags {
			if a, ok := c.actors[t.id]; ok && game.Nearby(a.target, p.Pos, 5) {
				r := box(l.scene.Min.X+t.x-13, l.scene.Min.Y+t.y-8, 26, 34).Intersect(l.scene)
				if !r.Empty() {
					c.input.buttons = append(c.input.buttons, button{r, action(game.ActInteract, int(t.id))})
				}
			}
		}
	}
	c.overworldControls(dst, working)
}

func (c *client) letters(elapsed time.Duration) int {
	rate := 105.0
	if c.fast {
		rate *= 2
	}
	return max(0, 3+int(rate*elapsed.Seconds()))
}

func (c *client) dialog(dst *ebiten.Image, title, s string, letters int) {
	r := c.dialogueText()
	titleFont.draw(dst, r.Min.X, r.Min.Y-titleFont.line()-1, titleFont.fit(title, r.Dx()-30), gold)
	bodyFont.paragraph(dst, r, s, paper, letters)
}

// dialogueText is the area below the speaker's name in the dialogue box.
func (c *client) dialogueText() image.Rectangle {
	r := c.layout.dialogue.Inset(6)
	r.Min.Y += titleFont.line() + 1
	r.Max.Y += 2 // The last line's descenders may overlap the inner padding.
	return r
}

func (c *client) noticeChunk() (string, bool) {
	r := c.dialogueText()
	lines := bodyFont.wrap(c.notice, r.Dx())
	pageSize := bodyFont.lines(r.Dy())
	page := min(c.noticePage, max(0, (len(lines)-1)/pageSize))
	from := page * pageSize
	to := min(len(lines), from+pageSize)
	return strings.Join(lines[from:to], " "), to < len(lines)
}

func (c *client) revealNotice() bool {
	chunk, more := c.noticeChunk()
	if c.letters(c.now.Sub(c.noticeAt)) < utf8.RuneCountInString(chunk) {
		c.noticeAt = c.now.Add(-time.Second)
		return true
	}
	if more {
		c.noticePage++
		c.noticeAt = c.now
		return true
	}
	return false
}

func (c *client) transitionUI(dst *ebiten.Image, s step) {
	k := c.view.progress(c.now)
	title := "Coastal League"
	if p := c.view.shown; p.Battle != nil {
		title = p.Battle.Title
	}
	msg := s.message(k)
	if msg == "" {
		msg = "Traveling..."
	}
	letters := c.letters(c.now.Sub(c.view.start))
	if s.kind == battleBeat && msg != s.beat.Text {
		letters = 1000
	}
	c.dialog(dst, title, msg, letters)
	r := c.layout.controls.Inset(6)
	smallFont.draw(dst, r.Min.X+1, r.Min.Y+8, "Tap Continue or press Enter to skip", mist)
	c.button(dst, box(r.Min.X, r.Min.Y+30, r.Dx(), 28), "Continue  »", named("skip"), !c.view.start.IsZero(), true)
	c.speedButton(dst, box(r.Min.X, r.Min.Y+63, r.Dx(), 24))
}

func (c *client) speedButton(dst *ebiten.Image, r image.Rectangle) {
	label := "Speed: 1x"
	if c.fast {
		label = "Speed: 2x"
	}
	c.button(dst, r, label, named("speed"), true, false)
}

func (c *client) starters(dst *ebiten.Image, p *game.Player, working bool) {
	r := c.layout.menu
	panel(dst, r)
	if p == nil {
		titleFont.center(dst, box(r.Min.X, r.Min.Y+12, r.Dx(), 18), "The Coastal League", gold)
		heading := "Connecting to Del Mar…"
		if c.connection == "Paused" {
			heading = "Paused"
		}
		bodyFont.center(dst, r, heading, paper)
		middle := r.Min.Y + r.Dy()/2
		if c.connection == "Paused" {
			bodyFont.paragraph(dst, box(r.Min.X+14, middle+14, r.Dx()-28, 3*bodyFont.line()), c.connectionDetail, mist, 1000)
			c.button(dst, box(r.Min.X+(r.Dx()-120)/2, middle+22+3*bodyFont.line(), 120, 30), "Play here", named("resume"), true, true)
		} else if c.connectionDetail != "" {
			smallFont.paragraph(dst, box(r.Min.X+14, middle+14, r.Dx()-28, 4*smallFont.line()), c.connectionDetail, mist, 1000)
		}
		return
	}
	y := r.Min.Y + max(58, (r.Dy()-101)/2)
	if dst != nil {
		if scene := c.images["scene-0.png"]; scene != nil {
			clip := dst.SubImage(r.Inset(2)).(*ebiten.Image)
			scale := max(float64(r.Dx())/240, float64(r.Dy())/140)
			draw(clip, scene, float64(r.Min.X)+(float64(r.Dx())-240*scale)/2, float64(r.Min.Y), scale, scale)
			rect(clip, r, color.NRGBA{16, 29, 38, 158})
		}
	}
	title := box(r.Min.X, y-49, r.Dx(), 22)
	titleFont.center(dst, title, "The Coastal League", gold)
	bodyFont.center(dst, title.Add(image.Pt(0, 20)), "Choose your first partner", paper)
	gap := 4
	w := (r.Dx() - 20 - 2*gap) / 3
	for i := range 3 {
		d := game.Dex[i]
		x := r.Min.X + 10 + i*(w+gap)
		card := box(x, y, w, 96)
		panel(dst, card)
		if dst != nil {
			c.beast(dst, i, float64(x+w/2-29), float64(y+1), .9, 0, false)
		}
		smallFont.center(dst, box(x, y+47, w, 16), game.Elements[d.Type], elemental(d.Type))
		c.button(dst, box(x+3, y+64, w-6, 28), d.Name, action(game.ActStarter, i), working, true)
	}
	smallFont.center(dst, box(r.Min.X, min(r.Max.Y-21, y+109), r.Dx(), 16), "Del Mar · District 01", mist)
	c.button(dst, box(r.Min.X+10, r.Max.Y-32, 110, 27), "Appearance", named("appearance"), working, false)
}

func elemental(e game.Element) color.RGBA {
	return [...]color.RGBA{ember, {123, 197, 216, 255}, leaf, mist}[e]
}

func (c *client) overworldControls(dst *ebiten.Image, working bool) {
	r := c.layout.controls
	size := 30
	if c.layout.wide {
		size = 34
	}
	x, y := r.Min.X+6, r.Min.Y+5
	for _, d := range []struct {
		x, y, dir int
	}{{1, 0, 3}, {0, 1, 1}, {2, 1, 2}, {1, 2, 0}} {
		button := box(x+d.x*size, y+d.y*size, size-1, size-1)
		c.button(dst, button, "", action(game.ActMove, d.dir), working, false)
		at := button.Min.Add(image.Pt(button.Dx()/2, button.Dy()/2))
		tint := paper
		if c.input.dir == d.dir {
			tint = ink
			at.Y++
		}
		for i := range 5 {
			w := 2*i + 1
			r := box(at.X-i, at.Y+i-2, w, 1)
			switch d.dir {
			case 0:
				r = box(at.X-i, at.Y+2-i, w, 1)
			case 1:
				r = box(at.X+i-2, at.Y-i, 1, w)
			case 2:
				r = box(at.X+2-i, at.Y-i, 1, w)
			}
			rect(dst, r, tint)
		}
	}
	rect(dst, box(x+size, y+size, size-1, size-1), deep)
	if c.layout.wide {
		c.button(dst, box(r.Max.X-42, r.Min.Y+22, 38, 42), "Talk", action(game.ActTalk, 0), working, true)
		w := (r.Dx() - 13) / 3
		for i, cmd := range []string{"Party", "Bag", "Guide"} {
			c.button(dst, box(x+i*(w+1), r.Max.Y-25, w, 22), cmd, named(strings.ToLower(cmd)), true, false)
		}
		return
	}
	x += 3*size + 7
	w := r.Max.X - x - 6
	c.button(dst, box(x, y+6, w, 36), "Talk", action(game.ActTalk, 0), working, true)
	c.button(dst, box(x, y+46, (w-4)/2, 24), "Party", named("party"), true, false)
	c.button(dst, box(x+(w+4)/2, y+46, (w-4)/2, 24), "Bag", named("bag"), true, false)
	c.button(dst, box(x, y+74, w, 22), "Guide", named("guide"), true, false)
}

func (c *client) battleMenu(dst *ebiten.Image, p *game.Player, working bool) {
	b := p.Battle
	active := p.Party[b.Active]
	message := "Choose your move."
	if b.OpponentAway {
		message = "Opponent disconnected. Waiting to reconnect."
	} else if b.Waiting {
		message = "Waiting for the other trainer..."
	} else if c.notice != "" {
		message = c.notice
	} else if active.HP == 0 {
		message = "Choose a conscious monster."
	} else if len(b.Log) != 0 {
		message = b.Log[len(b.Log)-1]
	}
	title := b.Title
	if b.Duel {
		timer := fmt.Sprintf("%ds · ", secondsLeft(c.now, c.duelUntil))
		title = timer + title
	}
	c.dialog(dst, title, message, 1000)
	r := c.layout.controls.Inset(5)
	sub := c.sub
	if active.HP == 0 {
		sub = "switch"
	}
	if b.Duel && sub == "items" {
		sub = "moves"
	}
	w := (r.Dx() - 3) / 2
	rows := 2
	if sub == "switch" {
		rows = 3
	}
	h := (r.Dy() - 24 - 3*rows) / rows
	cell := func(i int) image.Rectangle { return box(r.Min.X+(w+3)*(i%2), r.Min.Y+(h+3)*(i/2), w, h) }
	if !b.Waiting {
		switch sub {
		case "items":
			i := 0
			for j, item := range game.Items {
				if !b.Wild && item.Catch != 0 {
					continue
				}
				name := item.Name
				if name == "Grip Snare" && c.layout.wide {
					name = "Grip"
				}
				c.button(dst, cell(i), fmt.Sprintf("%s ×%d", name, p.Bag[j]), action(game.ActItem, j), working && p.Bag[j] > 0 && (j != 2 || active.HP < active.MaxHP()), true)
				i++
			}
		case "switch":
			for i, m := range p.Party {
				name := game.Dex[m.Species].Name
				c.button(dst, cell(i), fmt.Sprintf("%s  %d HP", name, m.HP), action(game.ActSwitch, m.ID), working && i != b.Active && m.HP > 0, true)
			}
		default:
			hasPP := false
			for i := range active.Moves() {
				hasPP = hasPP || active.PP[i] > 0
			}
			if !hasPP {
				c.button(dst, cell(0), "Struggle", action(game.ActAttack, 4), working, true)
			} else {
				for i, id := range active.Moves() {
					mv := game.Moves[id]
					cellBox := cell(i)
					enabled := working && active.PP[i] > 0
					c.button(dst, cellBox, "", action(game.ActAttack, i), enabled, true)
					fg := mist
					if enabled {
						fg = ink
					}
					smallFont.center(dst, box(cellBox.Min.X, cellBox.Min.Y+1, cellBox.Dx(), 12), smallFont.fit(mv.Name, cellBox.Dx()-6), fg)
					smallFont.center(dst, box(cellBox.Min.X, cellBox.Min.Y+13, cellBox.Dx(), 12), fmt.Sprintf("%s · %d PP", game.Elements[mv.Type], active.PP[i]), fg)
					rect(dst, box(cellBox.Min.X+4, cellBox.Max.Y-5, (cellBox.Dx()-8)*active.PP[i]/mv.PP, 2), elemental(mv.Type))
				}
			}
		}
	}
	x := r.Min.X
	tab := func(label string, cmd command, allowed bool) {
		width := (r.Dx() - 6) / 4
		c.button(dst, box(x, r.Max.Y-21, width, 21), label, cmd, allowed, false)
		x += width + 2
	}
	if b.Waiting || active.HP == 0 {
		if b.Duel {
			c.button(dst, box(x, r.Max.Y-21, 60, 21), "Forfeit", action(game.ActFlee, 0), working, false)
		}
		return
	}
	tab("Move", named("moves"), sub != "moves")
	if !b.Duel {
		tab("Bag", named("items"), sub != "items")
	}
	tab("Swap", named("switch"), sub != "switch")
	if b.Duel {
		tab("Forfeit", action(game.ActFlee, 0), working)
	} else if b.Wild {
		tab("Run", action(game.ActFlee, 0), working)
	}
}

func (c *client) menu(dst *ebiten.Image, p *game.Player, working bool) {
	r := c.layout.menu
	panel(dst, r)
	i := r.Inset(7)
	title := map[string]string{"party": "Party", "storage": "Storage", "bag": "Bag", "shop": "Supply Shop", "guide": "Guide", "account": "Account", "catalog": "Collection", "lessons": "Learn moves", "online": "Online riders", "rider": "Nearby rider", "profile": "Trainer profile", "duel-result": "Duel results", "record": "Battle record", "history": "Battle history", "duel": "Duel details"}[c.panel]
	if c.panel == "history" && c.history != nil && c.history.Rival != nil {
		title = "Rivalry"
	}
	titleFont.center(dst, box(i.Min.X, i.Min.Y, titleFont.width(title), 23), title, gold)
	c.button(dst, box(i.Max.X-49, i.Min.Y, 49, 23), "Back", named("back"), true, false)
	y := i.Min.Y + 29
	switch c.panel {
	case "party", "storage":
		c.partyMenu(dst, p, i, y, c.menuNotice(dst, i), working)
	case "bag", "shop":
		titleFont.draw(dst, i.Min.X, y, fmt.Sprintf("Cash $%d", p.Money), gold)
		y += 22
		for j, item := range game.Items {
			c.itemIcon(dst, j, i.Min.X, y+3, 1)
			row := box(i.Min.X+21, y, bodyFont.width(item.Name), 23)
			bodyFont.center(dst, row, item.Name, paper)
			baseline := row.Min.Y + (row.Dy()-bodyFont.cap+1)/2 + bodyFont.cap
			smallFont.draw(dst, row.Max.X+5, baseline-smallFont.ascent, fmt.Sprintf("×%d", p.Bag[j]), mist)
			if c.panel == "shop" {
				c.button(dst, box(i.Max.X-68, y, 68, 23), fmt.Sprintf("Buy $%d", item.Price), action(game.ActBuy, j), working && p.Money >= item.Price && p.Bag[j] < 99, true)
			}
			y += 25
		}
		bottom := i.Max.Y - c.menuNotice(dst, i) - 4
		bodyFont.paragraph(dst, box(i.Min.X, y+5, i.Dx(), max(0, bottom-y-5)), "Snares catch wild monsters. Tonics heal from Party or in battle.", mist, 1000)
	case "guide":
		c.guideMenu(dst, p, i, y, working)
	case "account":
		c.accountMenu(dst, p, i, y)
	case "catalog":
		c.catalog(dst, p, i, y)
	case "lessons":
		c.lessons(dst, p, i, y, working)
	case "online":
		c.onlineMenu(dst, i, y, working)
	case "rider", "profile":
		c.riderMenu(dst, i, y, working)
	case "duel-result":
		c.duelResultMenu(dst, p, i, y, working)
	case "record":
		c.recordMenu(dst, p, i, y, working)
	case "history":
		c.historyMenu(dst, p, i, y, working)
	case "duel":
		c.duelMenu(dst, i, y)
	}
}

// menuNotice wraps the latest message at the bottom of a menu and returns the height reserved for it.
func (c *client) menuNotice(dst *ebiten.Image, r image.Rectangle) int {
	lines := 2
	if c.layout.wide {
		lines = 1
	}
	h := lines * bodyFont.line()
	bodyFont.paragraph(dst, box(r.Min.X, r.Max.Y-h, r.Dx(), h+2), c.notice, gold, 1000)
	return h
}

func (c *client) partyMenu(dst *ebiten.Image, p *game.Player, r image.Rectangle, y, notice int, working bool) {
	list, other := p.Party, "storage"
	if c.panel == "storage" {
		list, other = p.Storage, "party"
	}
	label := fmt.Sprintf("Storage %d", len(p.Storage))
	if other == "party" {
		label = fmt.Sprintf("Party %d", len(p.Party))
	}
	c.button(dst, box(r.Max.X-94, y-2, 94, 23), label, named(other), true, false)
	count := fmt.Sprintf("%d monsters", len(list))
	bodyFont.center(dst, box(r.Min.X, y-2, bodyFont.width(count), 23), count, mist)
	y += 25
	// The selected monster's details sit above the menu notice; page buttons sit above those.
	details := r.Max.Y - notice - 49
	rows := max(1, min(8, (details-24-y)/24))
	page := min(c.page, max(0, (len(list)-1)/rows))
	first := page * rows
	for j := first; j < min(first+rows, len(list)); j++ {
		m := list[j]
		line := box(r.Min.X, y+(j-first)*24, r.Dx(), 22)
		c.listRow(dst, line, choice("select", m.ID), m.ID == c.selected, game.Dex[m.Species].Name, fmt.Sprintf("Lv%d  ·  HP %d/%d", m.Level, m.HP, m.MaxHP()))
	}
	if len(list) == 0 {
		bodyFont.draw(dst, r.Min.X, y+3, "No monsters here yet.", mist)
	}
	for _, m := range list {
		if m.ID != c.selected {
			continue
		}
		y := details
		d := game.Dex[m.Species]
		if dst != nil {
			c.beast(dst, m.Species, float64(r.Min.X), float64(y-5), .43, 0, false)
		}
		titleFont.draw(dst, r.Min.X+29, y-1, d.Name, paper)
		detail := fmt.Sprintf("%s  ·  XP %d/%d", game.Elements[d.Type], m.XP, m.NextXP())
		smallFont.draw(dst, r.Max.X-smallFont.width(detail), y-1+titleFont.ascent-smallFont.ascent, detail, mist)
		gauge(dst, box(r.Min.X+29, y+15, r.Dx()-29, 5), m.XP, m.NextXP(), gold)
		if c.panel == "storage" {
			c.button(dst, box(r.Min.X, y+23, r.Dx(), 24), "Withdraw", action(game.ActWithdraw, m.ID), working && len(p.Party) < game.PartyMax, true)
		} else {
			w := (r.Dx() - 4) / 3
			c.button(dst, box(r.Min.X, y+23, w, 24), "Lead", action(game.ActLead, m.ID), working && m.HP > 0 && m.ID != list[0].ID, false)
			c.button(dst, box(r.Min.X+w+2, y+23, w, 24), "Store", action(game.ActDeposit, m.ID), working && len(list) > 1, false)
			c.button(dst, box(r.Min.X+2*(w+2), y+23, w, 24), "Tonic", action(game.ActUse, m.ID), working && p.Bag[2] > 0 && m.HP > 0 && m.HP < m.MaxHP(), false)
		}
		break
	}
	if page > 0 || first+rows < len(list) {
		pos := y + rows*24
		c.button(dst, box(r.Min.X, pos, 59, 22), "« Prev", choice("page", page-1), page > 0, false)
		c.button(dst, box(r.Max.X-59, pos, 59, 22), "Next »", choice("page", page+1), first+rows < len(list), false)
	}
}

func (c *client) guideMenu(dst *ebiten.Image, p *game.Player, r image.Rectangle, y int, working bool) {
	bodyFont.paragraph(dst, box(r.Min.X, y, r.Dx(), 2*bodyFont.line()), "Arrows/WASD move. E talks. Tab selects. Enter confirms or skips.", mist, 1000)
	y += 2*bodyFont.line() + 4
	titleFont.draw(dst, r.Min.X, y, "Badges", gold)
	w := (r.Dx() - 50) / 3
	for j, name := range []string{"Water", "Grass", "Fire"} {
		x, tint := r.Min.X+50+j*w, mist
		mark := box(x, y+4, 8, 8)
		rect(dst, mark, ink)
		if p.Badges[j] {
			tint = leaf
			rect(dst, mark.Inset(1), elemental(game.Element(j+1)%3))
		}
		smallFont.draw(dst, x+11, y+titleFont.ascent-smallFont.ascent, name, tint)
	}
	y += titleFont.line() + 6
	titleFont.draw(dst, r.Min.X, y, "Nearby riders", gold)
	c.button(dst, box(r.Max.X-88, y-3, 88, 21), fmt.Sprintf("Online (%d)", c.online), action(game.ActOnline, 0), working, false)
	y += titleFont.line() + 3
	var neighbors []protocol.Avatar
	for id, a := range c.actors {
		if id != p.ID && game.Nearby(a.Pos, p.Pos, 5) {
			neighbors = append(neighbors, a.Avatar)
		}
	}
	slices.SortFunc(neighbors, func(a, b protocol.Avatar) int { return strings.Compare(a.Name, b.Name) })
	rows := max(1, (r.Max.Y-y-79)/23)
	page := min(c.page, max(0, (len(neighbors)-1)/rows))
	first := page * rows
	for j := first; j < min(first+rows, len(neighbors)); j++ {
		a := neighbors[j]
		c.button(dst, box(r.Min.X, y+(j-first)*23, r.Dx(), 22), a.Name, action(game.ActInteract, int(a.ID)), working, false)
	}
	if len(neighbors) == 0 {
		bodyFont.draw(dst, r.Min.X, y, "No riders within five steps.", mist)
	}
	if page > 0 || first+rows < len(neighbors) {
		c.button(dst, box(r.Min.X, r.Max.Y-72, 59, 21), "« Prev", choice("page", page-1), page > 0, false)
		c.button(dst, box(r.Max.X-59, r.Max.Y-72, 59, 21), "Next »", choice("page", page+1), first+rows < len(neighbors), false)
	}
	third := (r.Dx() - 4) / 3
	c.button(dst, box(r.Min.X, r.Max.Y-49, third, 22), "Collection", named("catalog"), true, false)
	c.button(dst, box(r.Min.X+third+2, r.Max.Y-49, third, 22), "Records", named("records"), working, false)
	_, _, lesson := p.NextLesson()
	c.button(dst, box(r.Max.X-third, r.Max.Y-49, third, 22), "Learn moves", named("lessons"), lesson, lesson)
	mapW := 52
	w = (r.Dx() - mapW - 8) / 2
	c.speedButton(dst, box(r.Min.X, r.Max.Y-25, w, 23))
	c.button(dst, box(r.Min.X+w+4, r.Max.Y-25, r.Dx()-mapW-w-8, 23), "Account", named("account"), true, false)
	c.button(dst, box(r.Max.X-mapW, r.Max.Y-25, mapW, 23), "Map", named("atlas"), true, true)
}

func (c *client) accountMenu(dst *ebiten.Image, p *game.Player, r image.Rectangle, y int) {
	field := func(label, value string) {
		smallFont.draw(dst, r.Min.X, y, label, mist)
		y += smallFont.line() + 1
		bodyFont.draw(dst, r.Min.X, y, bodyFont.fit(value, r.Dx()), paper)
		y += bodyFont.line() + 8
	}
	field("Rider name", p.Name)
	field("Discord account", cmp.Or(c.discord, "Unknown"))
	diagnostics := "Diagnostics: off"
	if c.diag.enabled.Load() {
		diagnostics = "Diagnostics: on"
	}
	c.button(dst, box(r.Min.X, y, r.Dx(), 24), diagnostics, named("diagnostics"), true, false)
	y += 28
	c.button(dst, box(r.Min.X, y, r.Dx(), 24), "Appearance", named("appearance"), true, false)
	y += 28
	text := "Your rider, monsters and badges are saved to this Discord account. Sign in with it on any device to continue."
	bottom := r.Max.Y - 34 - c.menuNotice(dst, r)
	bodyFont.paragraph(dst, box(r.Min.X, y, r.Dx(), max(0, bottom-30-y)), text, mist, 1000)
	c.button(dst, box(r.Min.X, bottom-26, r.Dx(), 24), "Artwork credits", named("credits"), true, false)
	label := "Log out"
	if c.signingOut.Load() {
		label = "Logging out…"
	}
	c.button(dst, box(r.Min.X, bottom+4, r.Dx(), 28), label, named("logout"), !c.signingOut.Load(), true)
}

// listRow is a selectable menu row with a name on the left and details on the right.
func (c *client) listRow(dst *ebiten.Image, r image.Rectangle, cmd command, selected bool, name, detail string) {
	c.button(dst, r, "", cmd, true, selected)
	if dst == nil {
		return
	}
	fg, dim := paper, mist
	if selected {
		fg, dim = ink, deep
	}
	if c.input.pressed(button{r, cmd}) {
		fg, dim = ink, deep
		r = r.Add(image.Pt(0, 1))
	}
	baseline := r.Min.Y + (r.Dy()-bodyFont.cap+1)/2 + bodyFont.cap
	bodyFont.draw(dst, r.Min.X+7, baseline-bodyFont.ascent, name, fg)
	detail = smallFont.fit(detail, r.Dx()-bodyFont.width(name)-20)
	smallFont.draw(dst, r.Max.X-7-smallFont.width(detail), baseline-smallFont.ascent, detail, dim)
}
