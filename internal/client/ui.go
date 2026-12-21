//go:build js && wasm

package client

import (
	"fmt"
	"image"
	"image/color"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text"
	"github.com/hajimehoshi/ebiten/v2/vector"
	"golang.org/x/image/font/basicfont"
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
				box(side, 29, 156, 66), box(side, 101, 156, 130), box(8, 28, lenW-16, 204), true}
		} else {
			c.layout = layout{box(0, 0, lenW, lenH), box(6, 28, 228, lenH-213),
				box(6, lenH-180, 228, 64), box(6, lenH-111, 228, 103),
				box(6, 28, 228, lenH-36), false}
		}
	}
	return lenW, lenH
}

func rect(dst *ebiten.Image, r image.Rectangle, tint color.Color) {
	if dst != nil && !r.Empty() {
		vector.FillRect(dst, float32(r.Min.X), float32(r.Min.Y), float32(r.Dx()), float32(r.Dy()), tint, false)
	}
}

func words(dst *ebiten.Image, x, y int, label string, tint color.Color) {
	if dst != nil {
		text.Draw(dst, label, basicfont.Face7x13, x, y+11, tint)
	}
}

func center(dst *ebiten.Image, r image.Rectangle, label string, tint color.Color) {
	words(dst, r.Min.X+(r.Dx()-7*utf8.RuneCountInString(label))/2, r.Min.Y+(r.Dy()-13)/2, label, tint)
}

func fit(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:max(0, n-1)]) + "~"
}

func wrap(s string, width int) []string {
	var out []string
	line := ""
	for _, w := range strings.Fields(s) {
		if line != "" && utf8.RuneCountInString(line)+1+utf8.RuneCountInString(w) > width {
			out = append(out, line)
			line = ""
		}
		if line != "" {
			line += " "
		}
		line += fit(w, width)
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}

func paragraph(dst *ebiten.Image, r image.Rectangle, s string, tint color.Color, letters int) {
	if dst == nil {
		return
	}
	for i, line := range wrap(s, r.Dx()/7) {
		if r.Min.Y+i*14+13 > r.Max.Y || letters <= 0 {
			break
		}
		runes := []rune(line)
		words(dst, r.Min.X, r.Min.Y+i*14, string(runes[:min(letters, len(runes))]), tint)
		letters -= len(runes) + 1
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
	center(dst, r, fit(label, (r.Dx()-4)/7), fg)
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
	words(dst, 8, 5, "L O W T I D E", gold)
	dot := ember
	if c.wire != nil {
		dot = leaf
	}
	rect(dst, box(w-123, 10, 4, 4), dot)
	words(dst, w-115, 5, c.connection, mist)
	if c.wire != nil {
		area := "THE COASTAL LEAGUE"
		if p != nil && len(p.Party) > 0 && l.wide {
			area = p.Name
		}
		if l.wide {
			words(dst, 135, 5, area, mist)
		}
	}
	sound := "SND"
	if c.muted {
		sound = "OFF"
	}
	c.button(dst, box(w-35, 3, 31, 18), sound, named("mute"), true, false)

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
			label := fit(m.Name, (l.scene.Dx()-20)/7)
			r := box(l.scene.Min.X+5, l.scene.Min.Y+5, len(label)*7+10, 17)
			rect(dst, r, plate)
			words(dst, r.Min.X+5, r.Min.Y+2, label, paper)
		}
	}
	if c.invite != nil {
		c.dialog(dst, "DUEL CHALLENGE", c.invite.Name+" wants a friendly duel.", 1000)
		r := l.controls.Inset(6)
		c.button(dst, box(r.Min.X, r.Min.Y+12, r.Dx(), 30), "Accept duel", action(game.ActAccept, int(c.invite.ID)), working, true)
		c.button(dst, box(r.Min.X, r.Min.Y+48, r.Dx(), 30), "Decline", action(game.ActDecline, int(c.invite.ID)), working, false)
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
			c.button(dst, box(r.Max.X-30, r.Min.Y+4, 25, 16), ">>", named("read"), true, false)
		}
	} else {
		c.dialog(dst, p.Name, message, 1000)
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
	r := c.layout.dialogue.Inset(6)
	words(dst, r.Min.X, r.Min.Y, fit(title, r.Dx()/7), gold)
	paragraph(dst, image.Rect(r.Min.X, r.Min.Y+15, r.Max.X, r.Max.Y+1), s, paper, letters)
}

func (c *client) noticeChunk() (string, bool) {
	lines := wrap(c.notice, (c.layout.dialogue.Dx()-12)/7)
	const pageSize = 3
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
	title := "COASTAL LEAGUE"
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
	words(dst, r.Min.X, r.Min.Y+7, "FIELD NOTES", mist)
	c.button(dst, box(r.Min.X, r.Min.Y+30, r.Dx(), 28), "Continue  >>", named("skip"), !c.view.start.IsZero(), true)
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
		center(dst, box(r.Min.X, r.Min.Y+12, r.Dx(), 18), "THE COASTAL LEAGUE", gold)
		center(dst, r, "Connecting to Del Mar...", paper)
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
	center(dst, title, "THE COASTAL LEAGUE", gold)
	center(dst, title.Add(image.Pt(0, 20)), "Choose a starter", paper)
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
		center(dst, box(x, y+47, w, 16), game.Elements[d.Type], elemental(d.Type))
		c.button(dst, box(x+3, y+64, w-6, 28), d.Name, action(game.ActStarter, i), working, true)
	}
	center(dst, box(r.Min.X, min(r.Max.Y-21, y+109), r.Dx(), 16), "DEL MAR  /  DISTRICT 01", mist)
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
	if b.Waiting {
		message = "Waiting for the other trainer..."
	} else if c.notice != "" {
		message = c.notice
	} else if active.HP == 0 {
		message = "Choose a conscious monster."
	} else if len(b.Log) != 0 {
		message = b.Log[len(b.Log)-1]
	}
	c.dialog(dst, b.Title, message, 1000)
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
				c.button(dst, cell(i), fmt.Sprintf("%s %d", name, p.Bag[j]), action(game.ActItem, j), working && p.Bag[j] > 0 && (j != 2 || active.HP < active.MaxHP()), true)
				i++
			}
		case "switch":
			for i, m := range p.Party {
				name := game.Dex[m.Species].Name
				c.button(dst, cell(i), fmt.Sprintf("%s %d", name, m.HP), action(game.ActSwitch, m.ID), working && i != b.Active && m.HP > 0, true)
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
					c.button(dst, cellBox, mv.Name, action(game.ActAttack, i), working && active.PP[i] > 0, true)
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
	if b.Wild || b.Duel {
		tab("Run", action(game.ActFlee, 0), working)
	}
}

func (c *client) menu(dst *ebiten.Image, p *game.Player, working bool) {
	r := c.layout.menu
	panel(dst, r)
	i := r.Inset(7)
	title := map[string]string{"party": "PARTY", "storage": "STORAGE", "bag": "BAG", "shop": "SUPPLY SHOP", "guide": "GUIDE"}[c.panel]
	words(dst, i.Min.X, i.Min.Y+5, title, gold)
	c.button(dst, box(i.Max.X-49, i.Min.Y, 49, 23), "Back", named("back"), true, false)
	y := i.Min.Y + 29
	switch c.panel {
	case "party", "storage":
		c.partyMenu(dst, p, i, y, working)
		if c.notice != "" {
			words(dst, i.Min.X, i.Max.Y-12, fit(c.notice, i.Dx()/7), gold)
		}
	case "bag", "shop":
		words(dst, i.Min.X, y, fmt.Sprintf("Cash $%d", p.Money), gold)
		y += 22
		for j, item := range game.Items {
			c.itemIcon(dst, j, i.Min.X, y+3, 1)
			words(dst, i.Min.X+21, y+5, fmt.Sprintf("%s x%d", item.Name, p.Bag[j]), paper)
			if c.panel == "shop" {
				c.button(dst, box(i.Max.X-68, y, 68, 23), fmt.Sprintf("Buy $%d", item.Price), action(game.ActBuy, j), working && p.Money >= item.Price && p.Bag[j] < 99, true)
			}
			y += 25
		}
		paragraph(dst, box(i.Min.X, y+5, i.Dx(), max(0, i.Max.Y-y-32)), "Snares catch wild monsters. Tonics heal from Party or in battle.", mist, 1000)
		if c.notice != "" {
			words(dst, i.Min.X, i.Max.Y-16, fit(c.notice, i.Dx()/7), gold)
		}
	case "guide":
		c.guideMenu(dst, p, i, y, working)
	}
}

func (c *client) partyMenu(dst *ebiten.Image, p *game.Player, r image.Rectangle, y int, working bool) {
	list, other := p.Party, "storage"
	if c.panel == "storage" {
		list, other = p.Storage, "party"
	}
	label := fmt.Sprintf("Storage %d", len(p.Storage))
	if other == "party" {
		label = fmt.Sprintf("Party %d", len(p.Party))
	}
	c.button(dst, box(r.Max.X-94, y-2, 94, 23), label, named(other), true, false)
	words(dst, r.Min.X, y+2, fmt.Sprintf("%d monsters", len(list)), mist)
	y += 25
	rows := max(1, min(8, (r.Max.Y-y-70)/24))
	page := min(c.page, max(0, (len(list)-1)/rows))
	first := page * rows
	for j := first; j < min(first+rows, len(list)); j++ {
		m := list[j]
		line := box(r.Min.X, y+(j-first)*24, r.Dx(), 22)
		c.button(dst, line, fmt.Sprintf("%s  Lv%d  %d/%d HP", game.Dex[m.Species].Name, m.Level, m.HP, m.MaxHP()), choice("select", m.ID), true, m.ID == c.selected)
	}
	if len(list) == 0 {
		words(dst, r.Min.X, y+3, "No monsters here yet.", mist)
	}
	for _, m := range list {
		if m.ID != c.selected {
			continue
		}
		y := r.Max.Y - 59
		words(dst, r.Min.X, y, fit(fmt.Sprintf("%s / %s / XP %d", game.Dex[m.Species].Name, game.Elements[game.Dex[m.Species].Type], m.XP), r.Dx()/7), paper)
		gauge(dst, box(r.Min.X, y+15, r.Dx(), 5), m.XP, m.NextXP(), gold)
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
		c.button(dst, box(r.Min.X, pos, 59, 22), "< Prev", choice("page", page-1), page > 0, false)
		c.button(dst, box(r.Max.X-59, pos, 59, 22), "Next >", choice("page", page+1), first+rows < len(list), false)
	}
}

func (c *client) guideMenu(dst *ebiten.Image, p *game.Player, r image.Rectangle, y int, working bool) {
	paragraph(dst, box(r.Min.X, y, r.Dx(), 29), "Arrows/WASD move. E talks. Tab selects. Enter confirms or skips.", paper, 1000)
	y += 31
	for j, name := range []string{"WATER", "GRASS", "FIRE"} {
		w := r.Dx() / 3
		tint, label := mist, name+" -"
		if p.Badges[j] {
			tint, label = leaf, name+" +"
		}
		center(dst, box(r.Min.X+j*w, y, w, 17), label, tint)
	}
	y += 20
	words(dst, r.Min.X, y, "NEARBY TRAINERS", gold)
	y += 16
	var neighbors []protocol.Avatar
	for id, a := range c.actors {
		if id != p.ID && game.Nearby(a.Pos, p.Pos, 5) {
			neighbors = append(neighbors, a.Avatar)
		}
	}
	slices.SortFunc(neighbors, func(a, b protocol.Avatar) int { return strings.Compare(a.Name, b.Name) })
	rows := max(1, (r.Max.Y-y-56)/23)
	page := min(c.page, max(0, (len(neighbors)-1)/rows))
	first := page * rows
	for j := first; j < min(first+rows, len(neighbors)); j++ {
		a := neighbors[j]
		c.button(dst, box(r.Min.X, y+(j-first)*23, r.Dx(), 22), "Duel "+a.Name, action(game.ActChallenge, int(a.ID)), working, false)
	}
	if len(neighbors) == 0 {
		words(dst, r.Min.X, y, "No riders within reach.", mist)
	}
	if page > 0 || first+rows < len(neighbors) {
		c.button(dst, box(r.Min.X, r.Max.Y-49, 59, 21), "< Prev", choice("page", page-1), page > 0, false)
		c.button(dst, box(r.Max.X-59, r.Max.Y-49, 59, 21), "Next >", choice("page", page+1), first+rows < len(neighbors), false)
	}
	c.speedButton(dst, box(r.Min.X, r.Max.Y-25, 82, 23))
	c.button(dst, box(r.Max.X-77, r.Max.Y-25, 77, 23), "Map", named("atlas"), true, true)
}
