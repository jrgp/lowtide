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
)

var uiFonts = fontSet{&titleFont.fontMetrics, &bodyFont.fontMetrics, &smallFont.fontMetrics}

// LayoutF draws at the canvas's device resolution, so the browser never resamples the
// game: the interface and the overworld are each scaled to it once, by Draw.
func (c *client) LayoutF(w, h float64) (float64, float64) {
	c.fit = fitCanvas(w, h, ebiten.Monitor().DeviceScaleFactor())
	c.relayout()
	return float64(c.fit.device.X), float64(c.fit.device.Y)
}

// Layout is never called because the game implements LayoutF.
func (c *client) Layout(w, h int) (int, int) {
	lw, lh := c.LayoutF(float64(w), float64(h))
	return int(lw), int(lh)
}

// relayout follows the canvas size and switches between the compact and D-pad layouts.
// Only the plain overworld is compact: battles and duel invites keep their controls.
func (c *client) relayout() {
	p := c.view.shown
	compact := c.padHidden && p != nil && len(p.Party) > 0 && p.Battle == nil && c.invite == nil && c.trade == nil
	switch {
	case c.layout.bounds.Size() != c.fit.ui:
		c.input.reset()
	case c.layout.compact != compact:
		// Buttons are rebuilt every frame, so held presses simply stop matching.
		c.input.focus = -1
	default:
		return
	}
	c.layout = screenLayout(c.fit.ui.X, c.fit.ui.Y, uiFonts, compact)
}

func rect(dst *ebiten.Image, r image.Rectangle, tint color.Color) {
	if dst != nil && !r.Empty() {
		vector.FillRect(dst, float32(r.Min.X), float32(r.Min.Y), float32(r.Dx()), float32(r.Dy()), tint, false)
	}
}

// button is a bevelled button with a label: gold when primary, sunk while pressed or held,
// flat and dim when disabled. Called with a nil dst, it adds the button to the input's.
func (c *client) button(dst *ebiten.Image, r image.Rectangle, label string, cmd command, enabled, primary bool) {
	c.iconLabel(dst, r, labelIcons[label], label, cmd, enabled, primary)
}

// buttonFrame adds a button or draws its frame. ok is false when it only added the button;
// otherwise content is where its content goes and t how it looks.
func (c *client) buttonFrame(dst *ebiten.Image, r image.Rectangle, cmd command, enabled, primary bool) (content image.Rectangle, t tone, ok bool) {
	b := button{r, cmd}
	i := &c.input
	if dst == nil {
		if enabled {
			i.buttons = append(i.buttons, b)
		} else {
			i.disabled = append(i.disabled, r)
		}
		return r, t, false
	}
	active := enabled && (i.pressed(b) || (cmd.op == game.ActMove && cmd.arg == i.dir))
	t = buttonTone(enabled, primary, active)
	return bevel(dst, r, t, active, enabled && c.focused(b)), t, true
}

// iconLabel is a button with an icon and a label: the icon above the label when the button
// is tall enough, beside it when wide enough, and otherwise the label alone.
func (c *client) iconLabel(dst *ebiten.Image, r image.Rectangle, icon, label string, cmd command, enabled, primary bool) {
	content, t, ok := c.buttonFrame(dst, r, cmd, enabled, primary)
	if !ok {
		return
	}
	fg := t.text
	content.Max.Y -= 2 // Center on the face above its lip.
	g := iconLabelGeometry(content, iconSize(icon), label, uiFonts)
	if g.icon.Empty() {
		titleFont.center(dst, content, titleFont.fit(label, labelRoom(r)), fg)
		return
	}
	c.icon(dst, icon, g.icon.Min.X, g.icon.Min.Y, fg)
	if g.small {
		smallFont.draw(dst, g.label.Min.X, g.label.Min.Y, label, fg)
	} else {
		titleFont.draw(dst, g.label.Min.X, g.label.Min.Y, label, fg)
	}
}

// buttonText is the color of text drawn on a button made by button.
func buttonText(enabled, primary, pressed bool) color.RGBA {
	return buttonTone(enabled, primary, pressed).text
}

// cell is a button showing a name with a detail, beside it or below it as space allows.
func (c *client) cell(dst *ebiten.Image, r image.Rectangle, name, detail string, cmd command, enabled, primary bool) {
	c.button(dst, r, "", cmd, enabled, primary)
	if dst == nil {
		return
	}
	pressed := enabled && c.input.pressed(button{r, cmd})
	if pressed {
		r = r.Add(image.Pt(0, 1))
	}
	fg := buttonText(enabled, primary, pressed)
	nameAt, detailAt, ok := cellText(r, name, detail, uiFonts)
	if !ok {
		name, detail = titleFont.fit(name, labelRoom(r)), smallFont.fit(detail, labelRoom(r))
		nameAt, detailAt, _ = cellText(r, name, detail, uiFonts)
	}
	titleFont.draw(dst, nameAt.Min.X, nameAt.Min.Y, name, fg)
	smallFont.draw(dst, detailAt.Min.X, detailAt.Min.Y, detail, fg)
}

func gauge(dst *ebiten.Image, r image.Rectangle, value, total int, tint color.RGBA) {
	rounded(dst, r, ink)
	inside := r.Inset(1)
	w := inside.Dx() * min(total, max(0, value)) / max(1, total)
	rect(dst, box(inside.Min.X, inside.Min.Y, w, inside.Dy()), tint)
}

// hpBar is the battle HUD's health bar, shared by its status cards and the monster selection:
// a gold HP label, then a gauge of hp out of total that turns from leaf to ember below a third.
func hpBar(dst *ebiten.Image, r image.Rectangle, hp, total int) {
	hpBarLabeled(dst, r, hp, total, gold)
}

// hpBarLabeled is hpBar with its HP label in another color, for gold or pressed cards.
func hpBarLabeled(dst *ebiten.Image, r image.Rectangle, hp, total int, label color.RGBA) {
	smallFont.draw(dst, r.Min.X, r.Max.Y-smallFont.ascent, "HP", label)
	tint := leaf
	if hp*3 < total {
		tint = ember
	}
	gauge(dst, image.Rect(r.Min.X+hpLabelWidth, r.Min.Y, r.Max.X, r.Max.Y), hp, total, tint)
}

// working is whether the interface takes actions for p, the player shown: connected, not
// waiting for a reply, and with the scene's images loaded.
func (c *client) working(p *game.Player) bool {
	return c.wire != nil && c.awaiting.IsZero() && c.ready(p)
}

func (c *client) interfaceAt(dst *ebiten.Image) {
	l := c.layout
	p := c.view.shown
	working := c.working(p)
	s, movingScene := c.view.current()
	if dst == nil && c.emoting && c.overworldIdle() {
		// The menu is modal: only its presets and the backdrop that closes it take input.
		c.emoteMenu(nil, working)
		return
	}
	c.header(dst, p, working, movingScene)
	if c.streak != nil {
		c.streakHUD(dst)
		if c.streakOpen {
			c.streakDetails(dst)
			return
		}
		if dst != nil && c.now.Before(c.streakNoticeAt) {
			defer c.drawStreakNotice(dst)
		}
	}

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
	if c.trade != nil && !movingScene && p.Battle == nil {
		if c.panel == "party" || c.panel == "storage" {
			c.menu(dst, p, working)
		} else {
			c.tradeMenu(dst, working)
		}
		return
	}
	if c.panel != "" && c.panel != "atlas" && !movingScene && p.Battle == nil && c.invite == nil {
		c.menu(dst, p, working)
		return
	}
	if p.Battle != nil && !movingScene {
		c.battleMenu(dst, p, working)
		return
	}
	if movingScene {
		c.transitionUI(dst, s)
		return
	}
	if c.journeyOn() {
		c.journeyScreen(dst)
		return
	}
	c.drawBubbles(dst, p)
	panel(dst, l.controls)
	c.placeCard(dst, p)
	if c.invite != nil {
		i := c.invite
		kind, wants, cancel, accept := "Duel challenge", " wants a friendly duel.", "Cancel challenge", "Accept duel"
		if i.Trade {
			kind, wants, cancel, accept = "Trade offer", " wants to trade monsters.", "Cancel offer", "Accept trade"
		}
		title := fmt.Sprintf("%s · %ds", kind, secondsLeft(c.now, c.inviteUntil))
		first, second := inviteButtons(l)
		noticePanel(dst, l.dialogue)
		if i.Outgoing {
			c.dialog(dst, title, "Waiting for "+i.Rider.Name+" to answer.", 1000)
			c.button(dst, first, cancel, action(game.ActCancelInvite, int(i.Rider.ID)), working, false)
		} else {
			c.dialog(dst, title, i.Rider.Name+wants, 1000)
			c.button(dst, first, accept, action(game.ActAccept, int(i.Rider.ID)), working, true)
			c.button(dst, second, "Decline", action(game.ActDecline, int(i.Rider.ID)), working, false)
		}
		return
	}
	if said := c.said(); said.prompt() {
		c.promptUI(dst, said, working)
		return
	}
	// Idle, landscape's dialogue box names the place; portrait leaves its room to the map,
	// which the place card names on arrival.
	said := c.said()
	if said.text != "" || l.wide {
		panel(dst, l.dialogue)
	}
	if said.text != "" {
		chunk, more := c.noticeChunk()
		c.dialog(dst, said.heading(""), chunk, c.letters(c.now.Sub(c.noticeAt)))
		if more {
			r := l.dialogue
			c.button(dst, box(r.Max.X-31, r.Min.Y+4, 26, 18), "»", named("read"), true, false)
		}
	} else if l.wide {
		m := game.World[p.Pos.Map]
		c.dialog(dst, m.Name, m.Subtitle+".", 1000)
	}
	if dst == nil && working && c.panel == "" {
		for _, t := range c.riderTaps(p) {
			c.input.buttons = append(c.input.buttons, button{t.Box, action(game.ActInteract, int(t.ID))})
		}
	}
	c.overworldControls(dst, working)
	if dst != nil && c.emoting && c.overworldIdle() {
		c.emoteMenu(dst, working)
	}
}

// riderTap is where tapping a nearby rider in the world opens their rider panel.
type riderTap struct {
	ID  int64
	Box image.Rectangle
}

// riderTaps are the visible riders within five steps and the boxes over their art and
// nametags that open them; this is how a rider reaches nearby riders to duel or trade.
func (c *client) riderTaps(p *game.Player) []riderTap {
	var out []riderTap
	v := c.layout.view
	for _, t := range c.tags {
		if a, ok := c.actors[t.id]; ok && game.Nearby(a.target, p.Pos, 5) {
			r := box(v.Min.X+t.x-13, v.Min.Y+t.y-8, 26, 34).Intersect(c.openView())
			if !r.Empty() {
				out = append(out, riderTap{t.id, r})
			}
		}
	}
	return out
}

// emoteMenu is the menu of game.Emotes over everything else, with a backdrop that closes it.
func (c *client) emoteMenu(dst *ebiten.Image, working bool) {
	l := c.layout
	g := emoteMenuGeometry(l, overworldControls(l, uiFonts).emote, uiFonts)
	if dst == nil {
		c.input.buttons = append(c.input.buttons, button{l.bounds, named("emote-close")})
	} else {
		rect(dst, l.bounds, color.NRGBA{9, 27, 34, 110})
		panel(dst, g.panel)
	}
	for i, r := range g.rows {
		c.button(dst, r, game.Emotes[i], action(game.ActEmote, i), working, false)
	}
}

// drawBubbles draws the emote each rider in view shows, above their nameplate, and each NPC
// in view shows, oldest first.
func (c *client) drawBubbles(dst *ebiten.Image, p *game.Player) {
	if dst == nil {
		return
	}
	c.shownBubbles = c.shownBubbles[:0]
	v := c.layout.view
	clip := dst.SubImage(v).(*ebiten.Image)
	// The nameplate's top, a scaled small-font line above its tag.
	above := c.worldFit.artToUI(c.worldFit.nameScale() * smallFont.line())
	type shown struct {
		t     tag
		emote int
	}
	var all []shown
	for _, t := range append(append(c.tags, c.self), c.beckoners...) {
		if e, ok := c.bubbles.emote(t.id, p.Pos.Map, c.now); ok && t.id != 0 && !t.battling {
			all = append(all, shown{t, e})
		}
	}
	// The newest emote goes on top where riders stand close together.
	slices.SortStableFunc(all, func(a, b shown) int { return c.bubbles[a.t.id].until.Compare(c.bubbles[b.t.id].until) })
	for _, s := range all {
		t, text := s.t, game.Emotes[s.emote]
		lift := above
		if t.id < 0 {
			lift = c.worldFit.artToUI(2) // NPCs have no nameplate: just above the head.
		}
		b, tip, at := bubbleGeometry(v, v.Min.Add(image.Pt(t.x, t.y-lift)), smallFont.width(text), uiFonts)
		rounded(clip, b, ink)
		rounded(clip, b.Inset(1), paper)
		for i := range 3 {
			half := 2 - i
			rect(clip, box(tip.X-half-1, b.Max.Y-1+i, 2*half+3, 1), ink)
			rect(clip, box(tip.X-half, b.Max.Y-1+i, 2*half+1, 1), paper)
		}
		smallFont.draw(clip, at.X, at.Y, text, ink)
		c.shownBubbles = append(c.shownBubbles, shownBubble{t.id, text, b.Intersect(v), image.Pt(t.x, t.y-lift).Add(v.Min)})
	}
}

// shownBubble is an emote bubble as drawn, in UI pixels, for browser tests: Rider is the
// rider's ID, or npcBubble for an NPC, and Above is the top of the rider's nameplate, or
// just above the NPC's head.
type shownBubble struct {
	Rider int64
	Text  string
	Box   image.Rectangle
	Above image.Point
}

// openView is the part of the overworld's view that the dialogue box leaves uncovered.
func (c *client) openView() image.Rectangle {
	v := c.layout.view
	if c.said().text != "" && v.Overlaps(c.layout.dialogue) {
		v.Max.Y = c.layout.dialogue.Min.Y
	}
	return v
}

// placeCard names the place for a moment after the rider arrives on a map, in portrait,
// whose dialogue box doesn't name it.
func (c *client) placeCard(dst *ebiten.Image, p *game.Player) {
	if dst == nil || !c.ready(p) {
		return
	}
	if p.Pos.Map != c.placeMap || c.placeAt.IsZero() {
		c.placeMap, c.placeAt = p.Pos.Map, c.now
	}
	m := game.World[p.Pos.Map]
	alpha := placeCardAlpha(c.now.Sub(c.placeAt))
	if c.layout.wide || alpha <= 0 {
		return
	}
	g := placeCardGeometry(c.layout.view, m.Name, m.Subtitle, uiFonts)
	rounded(dst, g.panel, fade(rim, alpha))
	rounded(dst, g.panel.Inset(1), fade(plate, alpha))
	titleFont.center(dst, g.name, g.nameText, fade(paper, alpha))
	for i, line := range g.subtitleLines {
		row := box(g.subtitle.Min.X, g.subtitle.Min.Y+i*uiFonts.small.line(), g.subtitle.Dx(), uiFonts.small.line())
		smallFont.center(dst, row, line, fade(mist, alpha))
	}
}

// fade is tint at opacity alpha.
func fade(tint color.RGBA, alpha float64) color.RGBA {
	k := func(v uint8) uint8 { return uint8(float64(v) * alpha) }
	return color.RGBA{k(tint.R), k(tint.G), k(tint.B), k(tint.A)}
}

func (c *client) letters(elapsed time.Duration) int {
	rate := 105.0
	if c.fast {
		rate *= 2
	}
	return max(0, 3+int(rate*elapsed.Seconds()))
}

func (c *client) dialog(dst *ebiten.Image, title, s string, letters int) {
	lines := dialogueTitle(c.layout, title, uiFonts)
	r := dialogueText(c.layout, len(lines), uiFonts)
	for i, line := range lines {
		titleFont.draw(dst, r.Min.X, r.Min.Y-(len(lines)-i)*titleFont.line()-1, line, gold)
	}
	bodyFont.paragraph(dst, r, s, paper, letters)
}

func (c *client) noticeChunk() (string, bool) {
	said := c.said()
	r := dialogueText(c.layout, len(dialogueTitle(c.layout, said.heading(""), uiFonts)), uiFonts)
	lines := bodyFont.wrap(said.text, r.Dx())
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

// promptUI shows a prompt, such as a trainer's challenge, in place of the dialogue box and
// controls. The focused answer is highlighted; it starts on the one that does nothing.
func (c *client) promptUI(dst *ebiten.Image, said line, working bool) {
	g := promptGeometry(c.layout, said, uiFonts)
	noticePanel(dst, g.panel)
	x := g.panel.Min.X + 8
	titleFont.draw(dst, x, g.nameY, g.name, gold)
	smallFont.draw(dst, x, g.roleY, said.role, mist)
	for i, s := range g.text {
		bodyFont.draw(dst, x, g.textY+i*bodyFont.line(), s, paper)
	}
	for i, s := range g.facts {
		bodyFont.draw(dst, x, g.facY+i*bodyFont.line(), s, leaf)
	}
	for i, r := range said.responses {
		c.button(dst, g.buttons[i], r.label, choice("respond", i), working, i == said.focus)
	}
}

// prompting is whether a prompt is on screen and takes the rider's input.
func (c *client) prompting() bool {
	return c.p != nil && c.p.Battle == nil && c.invite == nil && c.trade == nil && c.panel == "" && !c.streakOpen &&
		len(c.view.steps) == 0 && c.said().prompt()
}

// respond answers the prompt with response i once it is armed.
func (c *client) respond(i int) {
	said := c.said()
	r, ok := said.choose(i, c.now)
	if !ok {
		return
	}
	if r.op != 0 {
		if !c.awaiting.IsZero() {
			return
		}
		c.send(r.op, r.arg)
		if c.awaiting.IsZero() {
			return // Not sent; the prompt stays to answer again.
		}
	}
	c.notice = line{}
	c.input.reset()
	c.cue("select")
	if r.panel != "" {
		c.panel, c.page, c.selected = r.panel, 0, -1
	}
}

// Ordinary NPC lines are client presentation, unlike battles and live invites. A prompt
// lasts until it is answered.
func (c *client) npcDialogueActive() bool {
	if c.said().prompt() {
		return true
	}
	if c.said().speaker == "" {
		return false
	}
	chunk, more := c.noticeChunk()
	return more || c.letters(c.now.Sub(c.noticeAt)) < utf8.RuneCountInString(chunk)
}

func (c *client) transitionUI(dst *ebiten.Image, s step) {
	pages, waiting := c.reading()
	msg := pages[c.view.page]
	if msg == "" {
		msg = "Traveling..."
	}
	enabled := !c.view.start.IsZero()
	if s.reads() {
		enabled = waiting
	}
	g := transitionGeometry(c.layout, c.transitionTitle(s), uiFonts)
	if dst == nil {
		// While a message waits, a tap anywhere on the dialogue box reads on too.
		if waiting {
			c.input.buttons = append(c.input.buttons, button{c.layout.dialogue, named("skip")})
		}
	} else {
		panel(dst, g.panel)
		for i, line := range g.title {
			titleFont.draw(dst, g.text.Min.X, g.titleY+i*titleFont.line(), line, gold)
		}
		bodyFont.paragraph(dst, g.text, msg, paper, c.letters(c.now.Sub(c.view.pageAt)))
		if waiting && c.now.Sub(c.view.readyAt)%time.Second < 650*time.Millisecond {
			bodyFont.draw(dst, g.chevron.X, g.chevron.Y, "»", gold)
		}
		if !g.hint.Empty() {
			smallFont.paragraph(dst, g.hint, skipHint, mist, 1000)
		}
	}
	c.button(dst, g.cont, continueLabel, named("skip"), enabled, true)
	if p := c.view.shown; dst != nil && p.Battle != nil {
		c.battleEmblems(dst)
	}
}

// transitionTitle heads the dialogue box during a scene transition: the battle, with a
// duel's turn timer, or whoever speaks.
func (c *client) transitionTitle(s step) string {
	if s.speaker != "" {
		return s.speaker
	}
	b := c.view.shown.Battle
	if b == nil {
		return "Coastal League"
	}
	if b.Duel && c.p != nil && c.p.Battle != nil && c.p.Battle.Duel && !c.p.Battle.Waiting && !c.p.Battle.OpponentAway {
		return fmt.Sprintf("%ds · ", secondsLeft(c.now, c.duelUntil)) + b.Title
	}
	return b.Title
}

// reading pages the current step's message to fit the dialogue box, and reports whether
// it is a battle message that is fully animated and typed out and waits for Continue.
func (c *client) reading() (pages []string, waiting bool) {
	s, ok := c.view.current()
	if !ok {
		return []string{""}, false
	}
	k := c.view.progress(c.now)
	r := transitionGeometry(c.layout, c.transitionTitle(s), uiFonts).text
	pages = textPages(bodyFont.wrap(s.message(k), r.Dx()), bodyFont.lines(r.Dy()))
	c.view.page = min(c.view.page, len(pages)-1)
	waiting = s.reads() && !c.view.start.IsZero() && k == 1 &&
		c.letters(c.now.Sub(c.view.pageAt)) >= utf8.RuneCountInString(pages[c.view.page])
	return pages, waiting
}

// headerLayout lays out the top bar for the current online count.
func (c *client) headerLayout() headerLayout {
	online := -1
	if c.wire != nil {
		online = c.online
	}
	return headerGeometry(c.layout, &smallFont.fontMetrics, online)
}

// header draws the top bar and adds its buttons. The online count opens the player
// directory and looks like the status text until hovered, pressed or focused.
func (c *client) header(dst *ebiten.Image, p *game.Player, working, movingScene bool) {
	g := c.headerLayout()
	rect(dst, g.bar, plate)
	rect(dst, box(0, g.bar.Max.Y, g.bar.Dx(), headerHeight-g.bar.Dy()), rim)
	for _, x := range g.separators {
		separator(dst, x, g.bar.Min.Y+5, g.bar.Max.Y-5)
	}
	if !g.logo.Empty() {
		y := g.logo.Min.Y + (g.logo.Dy()-len(wordmark))/2
		c.icon(dst, "wordmark", g.logo.Min.X+1, y+1, ink)
		c.icon(dst, "wordmark", g.logo.Min.X, y, paper)
	}
	menus := p != nil && len(p.Party) > 0 && p.Battle == nil && !movingScene && c.invite == nil && c.trade == nil && !c.npcDialogueActive()
	connection, dot := c.connection, ember
	if c.wire != nil {
		connection, dot = onlineText(c.online), leaf
	}
	fg := paper
	if c.wire != nil && working && menus {
		c.flat(dst, g.online, action(game.ActOnline, 0), true)
	} else {
		fg = mist
	}
	rounded(dst, g.dot, dot)
	smallFont.draw(dst, g.label.Min.X, smallFont.capTop(g.label), smallFont.fit(connection, g.label.Dx()), fg)
	if c.wire != nil && !g.area.Empty() {
		if p != nil && len(p.Party) > 0 {
			c.headerName(dst, g, p, working && menus)
		} else {
			smallFont.draw(dst, g.area.Min.X, smallFont.capTop(g.area), smallFont.fit("The Coastal League", g.area.Dx()), mist)
		}
	}
	sound, soundTip := "sound", "Mute sound"
	if c.snd.silent() {
		sound, soundTip = "muted", "Unmute sound"
	}
	c.iconButton(dst, g.atlas, "map", "Map", named("atlas"), menus && !c.streakOpen)
	c.iconButton(dst, g.settings, "gear", "Settings", named("settings"), menus && !c.streakOpen)
	c.iconButton(dst, g.sound, sound, soundTip, named("mute"), true)
}

// headerName draws the rider's name in the top bar as a button that opens their own trainer
// profile. Like the online count, it looks like status text until hovered, pressed or focused.
func (c *client) headerName(dst *ebiten.Image, g headerLayout, p *game.Player, enabled bool) {
	r := headerName(g, smallFont.width(p.Name))
	cmd := action(game.ActDirectoryProfile, int(p.ID))
	fg := mist
	if enabled {
		if _, ok := c.flat(dst, r, cmd, true); !ok {
			return
		}
		fg = paper
		c.tip(dst, r, cmd, "Your trainer profile")
	}
	text := r.Inset(headerNamePad)
	smallFont.draw(dst, text.Min.X, smallFont.capTop(g.area), smallFont.fit(p.Name, text.Dx()), fg)
}

func (c *client) focused(b button) bool {
	i := &c.input
	return i.focus >= 0 && i.focus < len(i.buttons) && i.buttons[i.focus] == b
}

// flat adds a borderless button, as in the top bar, or draws its feedback: a sunken face while
// pressed, a gold outline when focused and a lighter face under the mouse. ok is false when
// it only added the button.
func (c *client) flat(dst *ebiten.Image, r image.Rectangle, cmd command, enabled bool) (pressed, ok bool) {
	b := button{r, cmd}
	i := &c.input
	if dst == nil {
		if enabled {
			i.buttons = append(i.buttons, b)
		} else {
			i.disabled = append(i.disabled, r)
		}
		return false, false
	}
	if !enabled {
		return false, true
	}
	pressed = i.pressed(b)
	mx, my := c.cursor()
	switch {
	case pressed:
		rounded(dst, r, ink)
	case c.focused(b):
		rounded(dst, r, gold)
		rounded(dst, r.Inset(1), tile)
	case i.hover && image.Pt(mx, my).In(r):
		rounded(dst, r, tile)
	}
	return pressed, true
}

// iconButton is a borderless button showing a pixel-art icon, with a tooltip on mouse hover
// or keyboard focus.
func (c *client) iconButton(dst *ebiten.Image, r image.Rectangle, icon string, tip string, cmd command, enabled bool) {
	pressed, ok := c.flat(dst, r, cmd, enabled)
	if !ok {
		return
	}
	fg := paper
	if !enabled {
		fg = rim
	}
	s := iconSize(icon)
	y := r.Min.Y + (r.Dy()-s.Y)/2
	if pressed {
		y++
	}
	c.icon(dst, icon, r.Min.X+(r.Dx()-s.X)/2, y, fg)
	if enabled && !pressed {
		c.tip(dst, r, cmd, tip)
	}
}

// tip shows a tooltip for the button at r on mouse hover or keyboard focus.
func (c *client) tip(dst *ebiten.Image, r image.Rectangle, cmd command, tip string) {
	b := button{r, cmd}
	if dst == nil || c.input.pressed(b) {
		return
	}
	if mx, my := c.cursor(); c.input.hover && image.Pt(mx, my).In(r) {
		c.tooltip = tooltip{tip, image.Pt(mx, my)}
	} else if c.focused(b) {
		c.tooltip = tooltip{tip, image.Pt(r.Min.X, r.Max.Y-10)}
	}
}

// tooltip is a label drawn last, above everything else, near the pointer.
type tooltip struct {
	text string
	at   image.Point
}

func (c *client) drawTooltip(dst *ebiten.Image) {
	t := c.tooltip
	c.tooltip = tooltip{}
	if t.text == "" {
		return
	}
	r := tooltipBox(c.layout.bounds, t.at, smallFont.width(t.text), smallFont.cap)
	rounded(dst, r, rim)
	rounded(dst, r.Inset(1), ink)
	smallFont.draw(dst, r.Min.X+4, smallFont.capTop(r), t.text, paper)
}

func (c *client) starters(dst *ebiten.Image, p *game.Player, working bool) {
	r := c.layout.menu
	panel(dst, r)
	if p == nil {
		titleFont.center(dst, box(r.Min.X, r.Min.Y+12, r.Dx(), 18), "The Coastal League", gold)
		heading := "Connecting to Del Mar…"
		switch c.connection {
		case "Paused":
			heading = "Paused"
		case "Updating":
			heading = "Updating Lowtide…"
		case "Outdated":
			heading = "Update needed"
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
	c.harbor(dst, r)
	l := starterGeometry(r, uiFonts)
	titleFont.center(dst, l.title, "The Coastal League", gold)
	bodyFont.center(dst, l.subtitle, "Choose your first partner", paper)
	for i, card := range l.cards {
		d := game.Dex[i]
		x, y, w := card.Min.X, card.Min.Y, card.Dx()
		panel(dst, card)
		if dst != nil {
			c.beast(dst, i, float64(x+w/2-29), float64(y+1), .9, 0, false)
		}
		element := game.Elements[d.Type]
		width := emblemWidth(&smallFont.fontMetrics, element)
		c.typeLabel(dst, smallFont, x+(w-width)/2, smallFont.capTop(box(x, y+47, w, 16)), d.Type, element, elemental(d.Type))
		c.button(dst, l.buttons[i], d.Name, action(game.ActStarter, i), working, true)
	}
	c.typeAdvice(dst, l)
	c.button(dst, l.appearance, "Appearance", named("appearance"), working, false)
}

// harbor fills panel r with the opening scene, dimmed, behind the first partner picker and
// the journey screen after it.
func (c *client) harbor(dst *ebiten.Image, r image.Rectangle) {
	if dst == nil {
		return
	}
	if scene := c.images["scene-0.png"]; scene != nil {
		clip := dst.SubImage(r.Inset(2)).(*ebiten.Image)
		scale := max(float64(r.Dx())/240, float64(r.Dy())/140)
		draw(clip, scene, float64(r.Min.X)+(float64(r.Dx())-240*scale)/2, float64(r.Min.Y), scale, scale)
		rect(clip, r, color.NRGBA{9, 27, 34, 158})
	}
}

// typeAdvice draws the first-partner picker's Type advantage panel.
func (c *client) typeAdvice(dst *ebiten.Image, l starterLayout) {
	if dst == nil {
		return
	}
	panel(dst, l.advice)
	panel(dst, l.tab)
	smallFont.center(dst, l.tab, starterAdvice, gold)
	t := bodyFont
	if l.smallMatchups {
		t = smallFont
	}
	for i, pair := range matchups {
		r := l.matchups[i]
		x, y := r.Min.X+(r.Dx()-matchupWidth(&t.fontMetrics, pair))/2, r.Min.Y
		for j, e := range pair {
			name := game.Elements[e]
			c.typeLabel(dst, t, x, y, e, name, elemental(e))
			x += emblemBox + emblemGap + t.width(name)
			if j == 0 {
				t.draw(dst, x, y, " beats ", paper)
				x += t.width(" beats ")
			}
		}
	}
	rect(dst, l.divider, rim)
	for i, s := range l.catch {
		smallFont.center(dst, box(l.advice.Min.X, l.catchTop+i*smallFont.line(), l.advice.Dx(), smallFont.line()), s, paper)
	}
	for i, s := range l.reassure {
		smallFont.center(dst, box(l.advice.Min.X, l.reassureTop+i*smallFont.line(), l.advice.Dx(), smallFont.line()), s, mist)
	}
}

func elemental(e game.Element) color.RGBA { return game.ElementColors[e] }

// emblem draws element e's pixel-art type emblem, emblemBox pixels square, at (x, y).
func (c *client) emblem(dst *ebiten.Image, e game.Element, x, y int) {
	if dst == nil {
		return
	}
	if c.emblems[e] == nil {
		c.emblems[e] = ebiten.NewImageFromImage(game.EmblemImage(e, 1))
	}
	draw(dst, c.emblems[e], float64(x), float64(y), 1, 1)
}

// typeLabel draws element e's emblem and then s, on the baseline of a line whose top is y.
func (c *client) typeLabel(dst *ebiten.Image, t *typeface, x, y int, e game.Element, s string, tint color.Color) {
	c.emblem(dst, e, x, y+t.ascent+1-emblemBox)
	t.draw(dst, x+emblemBox+emblemGap, y, s, tint)
}

// battleEmblems lets the battle cards' type emblems name their type: on mouse hover or
// keyboard focus, and for a moment after a tap. They never send a battle action.
func (c *client) battleEmblems(dst *ebiten.Image) {
	for side, m := range c.view.posed(c.now) {
		r := battleEmblem(c.layout.scene, side, uiFonts)
		cmd := choice("emblem", side)
		if dst == nil {
			c.input.buttons = append(c.input.buttons, button{r, cmd})
			continue
		}
		name := typeName(game.Dex[m.Species].Type)
		if c.tapped == side && c.now.Before(c.tappedUntil) {
			c.tooltip = tooltip{name, r.Min.Add(r.Size().Div(2))}
		}
		c.tip(dst, r, cmd, name)
	}
}

func (c *client) overworldControls(dst *ebiten.Image, working bool) {
	l := overworldControls(c.layout, uiFonts)
	if c.layout.compact {
		c.iconLabel(dst, l.toggle, "up", showPadLabel, named("controls"), true, false)
		c.tip(dst, l.toggle, named("controls"), "Show the on-screen D-pad")
	} else {
		c.hideControl(dst, l.toggle)
		c.tip(dst, l.toggle, named("controls"), "Hide the on-screen D-pad")
	}
	if !l.hub.Empty() {
		c.dpad(dst, l, working)
	}
	// Interact is subdued while nothing is in reach, so it never sends an Interact with no
	// answer.
	icon := func(name string) string {
		if l.plain {
			return ""
		}
		return name
	}
	c.iconLabel(dst, l.interact, icon("interact"), interactLabel, action(game.ActTalk, 0), working && c.talkable(), true)
	for _, b := range []struct {
		r           image.Rectangle
		icon, label string
		cmd         command
	}{
		{l.emote, "emote", emoteLabel, named("emote")}, {l.party, "party", monstersLabel, named("party")},
		{l.bag, "bag", "Bag", named("bag")}, {l.menu, "menu", menuLabel, named("main")},
	} {
		c.iconLabel(dst, b.r, icon(b.icon), b.label, b.cmd, true, false)
	}
}

// hideControl is the small text control on the D-pad panel's lower edge that hides the pad.
func (c *client) hideControl(dst *ebiten.Image, r image.Rectangle) {
	if _, ok := c.flat(dst, r, named("controls"), true); !ok {
		return
	}
	s := iconSize("down")
	w := smallFont.width(hidePadLabel) + 1 + iconGap + s.X
	x, y := r.Min.X+(r.Dx()-w)/2, smallFont.capTop(image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Max.Y-2))
	smallFont.draw(dst, x, y, hidePadLabel, mist)
	top := y + smallFont.ascent - smallFont.cap
	c.icon(dst, "down", x+w-s.X, top+(smallFont.cap-s.Y+1)/2, mist)
}

// dpad draws the D-pad as one cross: four arms, each a direction's button, around a recessed
// center. A held or pressed arm sinks. Each arm takes touches anywhere in its target.
func (c *client) dpad(dst *ebiten.Image, l padLayout, working bool) {
	if dst == nil {
		for dir, r := range l.targets {
			c.buttonFrame(nil, r, action(game.ActMove, dir), working, false)
		}
		return
	}
	t := buttonTone(working, false, false)
	s := l.hub.Dx()
	across := image.Rect(l.arrows[1].Min.X, l.hub.Min.Y, l.arrows[2].Max.X, l.hub.Max.Y)
	down := image.Rect(l.hub.Min.X, l.arrows[3].Min.Y, l.hub.Max.X, l.arrows[0].Max.Y)
	bars := [2]image.Rectangle{across, down}
	for _, r := range bars {
		rounded(dst, r, ink)
	}
	for _, r := range bars {
		rounded(dst, r.Inset(1), t.lo)
	}
	faces := bars
	for i := range faces {
		faces[i] = faces[i].Inset(1)
		faces[i].Max.Y -= 2
		rounded(dst, faces[i], t.face)
	}
	if working {
		rect(dst, image.Rect(faces[1].Min.X+2, faces[1].Min.Y, faces[1].Max.X-2, faces[1].Min.Y+1), t.hi)
		rect(dst, image.Rect(faces[0].Min.X+2, faces[0].Min.Y, l.hub.Min.X+1, faces[0].Min.Y+1), t.hi)
		rect(dst, image.Rect(l.hub.Max.X-1, faces[0].Min.Y, faces[0].Max.X-2, faces[0].Min.Y+1), t.hi)
	}
	inset(dst, l.hub.Inset(s/5))
	for dir, r := range l.arrows {
		b := button{l.targets[dir], action(game.ActMove, dir)}
		bar := bars[1]
		if dir == 1 || dir == 2 {
			bar = bars[0]
		}
		arm := r.Intersect(bar.Inset(1))
		pressed := working && (c.input.pressed(b) || c.input.dir == dir)
		if pressed {
			rect(dst, arm, pressedTone.face)
			rect(dst, box(arm.Min.X, arm.Min.Y, arm.Dx(), 1), pressedTone.lo)
		}
		if working && c.focused(b) {
			outline(dst, r, gold)
		}
		at := r.Min.Add(image.Pt(r.Dx()/2, r.Dy()/2-1))
		if pressed {
			at.Y++
		}
		for i := range 5 {
			w := 2*i + 1
			tri := box(at.X-i, at.Y+i-2, w, 1)
			switch dir {
			case 0:
				tri = box(at.X-i, at.Y+2-i, w, 1)
			case 1:
				tri = box(at.X+i-2, at.Y-i, 1, w)
			case 2:
				tri = box(at.X+2-i, at.Y-i, 1, w)
			}
			rect(dst, tri, t.text)
		}
	}
}

func (c *client) battleMenu(dst *ebiten.Image, p *game.Player, working bool) {
	b := p.Battle
	active := p.Party[b.Active]
	if c.sub == "item-info" && !b.Duel && !b.Waiting && active.HP > 0 {
		c.itemList(dst, p, "item-info", b.Wild, false)
		return
	}
	if c.sub == "tonic" && !b.Duel && !b.Waiting && active.HP > 0 && p.Bag[c.tonicItem] > 0 {
		c.tonicMenu(dst, p, working)
		return
	}
	defer c.battleEmblems(dst)
	sub := c.sub
	if active.HP == 0 {
		sub = "switch"
	}
	if b.Duel && sub == "items" {
		sub = "moves"
	}
	if sub == "switch" && !b.Waiting {
		c.switchMenu(dst, p, working)
		return
	}
	panel(dst, c.layout.dialogue)
	panel(dst, c.layout.controls)
	message := "Choose your move."
	if b.OpponentAway {
		message = "Opponent disconnected. Waiting to reconnect."
	} else if b.Waiting {
		message = "Waiting for the other trainer..."
	} else if said := c.said(); said.text != "" {
		message = said.text
	} else if len(b.Log) != 0 {
		message = b.Log[len(b.Log)-1]
	}
	title := b.Title
	if said := c.said(); said.text != "" && said.speaker != "" && !b.Waiting && !b.OpponentAway {
		title = said.speaker
	}
	if b.Duel {
		timer := fmt.Sprintf("%ds · ", secondsLeft(c.now, c.duelUntil))
		title = timer + title
	}
	c.dialog(dst, title, message, 1000)
	tabs := battleTabLabels(b.Duel, b.Wild)
	l := battleControls(c.layout.controls, 2, 2, tabs, uiFonts)
	cell := func(i int) image.Rectangle { return l.cells[i] }
	if !b.Waiting {
		switch sub {
		case "items":
			cells := bagCells(c.layout.controls, tabs, b.Wild, uiFonts)
			for i, j := range bagItems(b.Wild) {
				item := game.Items[j]
				cmd, enabled := action(game.ActItem, j), working && p.Bag[j] > 0
				if item.Usable() {
					// A tonic or Cordial opens the picker of the party monsters it can help.
					cmd, enabled = choice("tonic", j), enabled && slices.Contains(itemTargets(item, p.Party), true)
				}
				c.cell(dst, cells[i], item.Name, ownedItems(p.Bag[j]), cmd, enabled, true)
			}
			c.button(dst, cells[len(cells)-1], itemInfoLabel, named("item-info"), true, false)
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
					cmd := action(game.ActAttack, i)
					c.button(dst, cellBox, "", cmd, enabled, true)
					if enabled && c.input.pressed(button{cellBox, cmd}) {
						cellBox = cellBox.Add(image.Pt(0, 1))
					}
					fg := buttonText(enabled, true, false)
					name, detail := moveText(cellBox)
					smallFont.center(dst, name, smallFont.fit(mv.Name, labelRoom(cellBox)), fg)
					if text := moveDetail(mv, active.PP[i]); emblemWidth(&smallFont.fontMetrics, text) <= labelRoom(cellBox) {
						x := detail.Min.X + (detail.Dx()-emblemWidth(&smallFont.fontMetrics, text))/2
						c.typeLabel(dst, smallFont, x, smallFont.capTop(detail), mv.Type, text, fg)
					} else {
						smallFont.center(dst, detail, smallFont.fit(text, labelRoom(cellBox)), fg)
					}
					rect(dst, box(cellBox.Min.X+buttonPad, cellBox.Max.Y-5, labelRoom(cellBox)*active.PP[i]/mv.PP, 2), elemental(mv.Type))
				}
			}
		}
	}
	c.battleTabs(dst, p, l.tabs, sub, working)
}

// switchMenu shows the party as cards, in party order, to choose the monster to send in. It
// reads the latest battle state: the party's live HP and, in a duel, the duel's own party.
func (c *client) switchMenu(dst *ebiten.Image, p *game.Player, working bool) {
	b := p.Battle
	forced := p.Party[b.Active].HP == 0
	g := switchGeometry(c.layout, battleTabLabels(b.Duel, b.Wild), uiFonts)
	panel(dst, g.panel)
	heading, font, tint := "Choose a monster", titleFont, gold
	if forced {
		heading = "Choose a replacement"
	}
	if said := c.said(); said.text != "" {
		heading, font, tint = said.text, bodyFont, paper
	}
	if b.Duel {
		heading = fmt.Sprintf("%ds · ", secondsLeft(c.now, c.duelUntil)) + heading
	}
	font.draw(dst, g.heading.Min.X, g.heading.Min.Y, font.fit(heading, g.heading.Dx()), tint)
	for i, m := range p.Party {
		c.switchCard(dst, g.cards[i], m, action(game.ActSwitch, m.ID), working && switchable(p, i))
	}
	c.battleTabs(dst, p, g.tabs, "switch", working)
}

// switchCard draws a party monster's selection card. Fainted monsters have an empty bar and
// say so; they and the monster already out are disabled.
func (c *client) switchCard(dst *ebiten.Image, k switchCard, m game.Monster, cmd command, enabled bool) {
	c.button(dst, k.card, "", cmd, enabled, false)
	if dst == nil {
		return
	}
	pressed := enabled && c.input.pressed(button{k.card, cmd})
	if pressed {
		k = cardLines(k.card.Add(image.Pt(0, 1)), uiFonts)
	}
	fg, level, numbers := buttonText(enabled, false, pressed), gold, mist
	if pressed {
		level, numbers = ink, ink
	} else if !enabled {
		level = mist
	}
	s := game.Dex[m.Species]
	c.emblem(dst, s.Type, k.emblem.Min.X, k.emblem.Min.Y)
	titleFont.draw(dst, k.name.Min.X, k.name.Min.Y, titleFont.fit(s.Name, k.name.Dx()), fg)
	hpBar(dst, k.bar, m.HP, m.MaxHP())
	lv := levelText(m.Level)
	smallFont.draw(dst, k.detail.Min.X, k.detail.Min.Y, lv, level)
	hp := switchHP(m.HP, m.MaxHP(), lv, k.detail.Dx(), &smallFont.fontMetrics)
	if m.HP == 0 {
		hp, numbers = faintedLabel, ember
	}
	smallFont.draw(dst, k.detail.Max.X-smallFont.width(hp), k.detail.Min.Y, hp, numbers)
}

// battleTabs draws the tabs under the battle controls, or only Forfeit in a duel while
// waiting or choosing a replacement, when the other tabs don't apply.
func (c *client) battleTabs(dst *ebiten.Image, p *game.Player, tabs []image.Rectangle, sub string, working bool) {
	b := p.Battle
	if b.Waiting || p.Party[b.Active].HP == 0 {
		if b.Duel {
			forfeit := tabs[len(tabs)-1]
			c.button(dst, box(tabs[0].Min.X, forfeit.Min.Y, max(60, forfeit.Dx()), forfeit.Dy()), "Forfeit", action(game.ActFlee, 0), working, false)
		}
		return
	}
	for i, label := range battleTabLabels(b.Duel, b.Wild) {
		cmd, allowed := map[string]command{"Move": named("moves"), "Bag": named("items"), "Swap": named("switch")}[label], true
		switch label {
		case "Move":
			allowed = sub != "moves"
		case "Bag":
			allowed = sub != "items"
		case "Swap":
			allowed = sub != "switch"
		default:
			cmd, allowed = action(game.ActFlee, 0), working
		}
		if label == "Run" {
			c.button(dst, tabs[i], label, cmd, allowed, false)
		} else {
			c.tab(dst, tabs[i], label, cmd, true, !allowed)
		}
	}
}

// tab is one of a row of tabs. The current one sinks, with a gold label and underline.
func (c *client) tab(dst *ebiten.Image, r image.Rectangle, label string, cmd command, enabled, current bool) {
	if !current {
		c.button(dst, r, label, cmd, enabled, false)
		return
	}
	if dst == nil {
		c.input.disabled = append(c.input.disabled, r)
		return
	}
	in := bevel(dst, r, pressedTone, true, false)
	rect(dst, box(r.Min.X+4, r.Max.Y-4, r.Dx()-8, 1), gold)
	in.Max.Y -= 3
	titleFont.center(dst, in, titleFont.fit(label, labelRoom(r)), gold)
}

func (c *client) menu(dst *ebiten.Image, p *game.Player, working bool) {
	if c.panel == "bag" || c.panel == "shop" {
		c.itemList(dst, p, c.panel, true, working)
		return
	}
	if c.panel == "use" {
		c.tonicMenu(dst, p, working)
		return
	}
	if c.panel == "monster" {
		c.monsterProfile(dst, p, working)
		return
	}
	r := c.layout.menu
	menuPanel(dst, c.layout)
	i := r.Inset(7)
	// Party and Storage show their tabs instead of a title.
	title := map[string]string{"main": "Menu", "settings": "Settings", "guide": "Guide", "account": "Account", "catalog": "Monsters caught", "lessons": "Moves", "online": "Player directory", "rider": "Nearby rider", "profile": "Trainer profile", "duel-result": "Duel results", "record": "Battle record", "history": "Battle history", "duel": "Duel details"}[c.panel]
	if c.panel == "history" && c.history != nil && c.history.Rival != nil {
		title = "Rivalry"
	}
	titleFont.center(dst, box(i.Min.X, i.Min.Y, titleFont.width(title), 23), title, gold)
	c.button(dst, backButton(i), "Back", named("back"), true, false)
	y := i.Min.Y + 29
	switch c.panel {
	case "party", "storage":
		c.menuNotice(dst, i)
		c.partyMenu(dst, p, working)
	case "main":
		c.mainMenu(dst, p, i, y, working)
	case "settings":
		c.settingsMenu(dst, p, i, y, working)
	case "guide":
		c.guideMenu(dst, p, i, y)
	case "account":
		c.accountMenu(dst, p, i, y)
	case "catalog":
		c.catalog(dst, p, i, y)
	case "lessons":
		c.lessons(dst, p, i, y, working)
	case "online":
		c.directoryMenu(dst, i, y, working)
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

func (c *client) itemList(dst *ebiten.Image, p *game.Player, mode string, snares, working bool) {
	g := itemListGeometry(c.layout, mode, snares, uiFonts)
	panel(dst, g.panel)
	title := "Bag"
	switch mode {
	case "shop":
		title = "Supply Shop"
	case "item-info":
		title = "Item info"
	}
	titleFont.center(dst, box(g.panel.Min.X+7, g.back.Min.Y, titleFont.width(title), g.back.Dy()), title, gold)
	c.button(dst, g.back, "Back", named("back"), true, false)
	if !g.cash.Empty() {
		titleFont.draw(dst, g.cash.Min.X, g.cash.Min.Y, fmt.Sprintf("Cash $%d", p.Money), gold)
		bodyFont.paragraph(dst, g.notice, c.said().text, gold, 1000)
	}
	for j, row := range g.rows {
		if row.name.Empty() {
			continue
		}
		item := game.Items[j]
		c.itemIcon(dst, j, row.icon.Min.X, row.icon.Min.Y, 1)
		name := row.name
		name.Max.X = name.Min.X + bodyFont.width(item.Name)
		bodyFont.center(dst, name, item.Name, paper)
		owned := ownedItems(p.Bag[j])
		qty := row.owned
		qty.Min.X = qty.Max.X - smallFont.width(owned)
		smallFont.center(dst, qty, owned, mist)
		if !row.buy.Empty() {
			c.button(dst, row.buy, purchaseLabel(item), action(game.ActBuy, j), working && p.Money >= item.Price && p.Bag[j] < game.ItemStackMax, true)
		}
		if !row.use.Empty() {
			c.button(dst, row.use, useLabel, choice("use", j), working && p.Bag[j] > 0 && slices.Contains(itemTargets(item, p.Party), true), true)
		}
		smallFont.paragraph(dst, row.desc, row.text, paper, 1000)
	}
}

// menuNotice wraps the latest message at the bottom of a menu and returns the height reserved for it.
func (c *client) menuNotice(dst *ebiten.Image, r image.Rectangle) int {
	lines := 2
	if c.layout.wide {
		lines = 1
	}
	h := lines * bodyFont.line()
	bodyFont.paragraph(dst, box(r.Min.X, r.Max.Y-h, r.Dx(), h+2), c.said().text, gold, 1000)
	return h
}

// partyMenu draws Party or Storage: the two lists' tabs, a page of monster cards sized to
// the screen, the page controls when the list needs more than one page, and the selected
// monster's summary and actions.
func (c *client) partyMenu(dst *ebiten.Image, p *game.Player, working bool) {
	list := p.Party
	if c.panel == "storage" {
		list = p.Storage
	}
	g := rosterGeometry(c.layout, len(list), c.panel == "party" && c.trade == nil, uiFonts)
	for i, label := range rosterTabLabels(len(p.Party), len(p.Storage)) {
		panel := [2]string{"party", "storage"}[i]
		c.button(dst, g.tabs[i], label, named(panel), true, c.panel == panel)
	}
	page := min(c.page, g.pages(len(list))-1)
	first := page * g.perPage()
	for j := first; j < min(first+g.perPage(), len(list)); j++ {
		m := list[j]
		// Outside a trade a card opens the monster's profile; in one it picks the offer.
		cmd := choice("monster", m.ID)
		if c.trade != nil {
			cmd = choice("select", m.ID)
		}
		c.rosterCard(dst, g.cards[j-first], m, cmd, true, m.ID == c.selected)
	}
	if len(list) == 0 && dst != nil {
		empty := "No monsters in Storage yet."
		if c.panel == "party" {
			empty = "No monsters in your Party yet."
		}
		bodyFont.draw(dst, g.cards[0].card.Min.X, g.cards[0].card.Min.Y+4, empty, mist)
	}
	if !g.prev.Empty() {
		c.button(dst, g.prev, prevLabel, choice("page", page-1), page > 0, false)
		c.button(dst, g.next, nextLabel, choice("page", page+1), page+1 < g.pages(len(list)), false)
		last := min(first+g.perPage(), len(list))
		smallFont.center(dst, g.position, rosterPosition(first+1, last, len(list)), mist)
	}
	c.rosterPages = g.pages(len(list))
	for _, m := range list {
		if m.ID != c.selected {
			continue
		}
		c.rosterSummary(dst, g.summary, m)
		if t := c.trade; t != nil {
			offered := t.Mine != nil && t.Mine.ID == m.ID
			c.button(dst, g.actions, tradeOfferLabel, action(game.ActTradeOffer, m.ID), working && !offered && tradeCanOffer(*t), true)
		} else {
			c.rosterActions(dst, g.actions, p, m, c.panel == "storage", working)
		}
		return
	}
	if len(list) > 0 && dst != nil {
		hint := "Select a monster to see its profile."
		if c.trade != nil {
			hint = "Select a monster to offer " + c.trade.Partner.Name + "."
		}
		smallFont.draw(dst, g.summary.Min.X, smallFont.capTop(g.summary), smallFont.fit(hint, g.summary.Dx()), mist)
	}
}

// rosterActions are what can be done with monster m where it is: Lead, Move to Storage and
// the items used on monsters in the Party, or Add to Party from Storage.
func (c *client) rosterActions(dst *ebiten.Image, r image.Rectangle, p *game.Player, m game.Monster, stored, working bool) {
	if stored {
		c.button(dst, r, addLabel, action(game.ActWithdraw, m.ID), working && len(p.Party) < game.PartyMax, true)
		return
	}
	b := partyActionButtons(r, uiFonts)
	c.button(dst, b[0], "Lead", action(game.ActLead, m.ID), working && m.HP > 0 && m.ID != p.Party[0].ID, false)
	c.button(dst, b[1], moveLabel, action(game.ActDeposit, m.ID), working && len(p.Party) > 1, false)
	i := 2
	for j, item := range game.Items {
		if item.Usable() {
			c.button(dst, b[i], item.Name, action(game.ActItem, game.ItemTarget(j, m.ID)), working && p.Bag[j] > 0 && item.CanUse(m), false)
			i++
		}
	}
}

// ownedMonster finds the rider's monster id and whether it is in Storage.
func ownedMonster(p *game.Player, id int) (m game.Monster, stored, ok bool) {
	for i, list := range [][]game.Monster{p.Party, p.Storage} {
		if j := slices.IndexFunc(list, func(m game.Monster) bool { return m.ID == id }); j >= 0 {
			return list[j], i == 1, true
		}
	}
	return game.Monster{}, false, false
}

// profileOf lays out the profile of the rider's monster id.
func (c *client) profileOf(p *game.Player, id int) (m game.Monster, stored, ok bool, g profileLayout) {
	m, stored, ok = ownedMonster(p, id)
	moves, origin := 0, ""
	if ok {
		moves, origin = len(m.Moves()), originText(m.Origin)
	}
	return m, stored, ok, profileGeometry(c.layout, moves, origin, uiFonts)
}

// monsterProfile is the selected monster's profile: its sprite, name, type and level, its
// HP and XP, every move it knows and where it came from, scrolled in its view when that
// doesn't fit, with Back and the actions it has in Party or Storage.
func (c *client) monsterProfile(dst *ebiten.Image, p *game.Player, working bool) {
	m, stored, ok, g := c.profileOf(p, c.selected)
	c.monsterScroll = max(0, min(c.monsterScroll, g.maxScroll()))
	menuPanel(dst, c.layout)
	titleFont.draw(dst, g.title.Min.X, titleFont.capTop(g.title), titleFont.fit(profileTitle, g.title.Dx()), gold)
	c.button(dst, g.back, "Back", named("back"), true, false)
	if !g.up.Empty() {
		c.button(dst, g.up, scrollUpLabel, choice("scroll", c.monsterScroll-g.scrollStep()), c.monsterScroll > 0, false)
		c.button(dst, g.down, scrollDownLabel, choice("scroll", c.monsterScroll+g.scrollStep()), c.monsterScroll < g.maxScroll(), false)
	}
	c.menuNotice(dst, c.layout.menu.Inset(7))
	if !ok {
		if dst != nil {
			bodyFont.paragraph(dst, g.view, "This monster is no longer yours.", mist, 1000)
		}
		return
	}
	c.rosterActions(dst, g.actions, p, m, stored, working)
	if dst == nil {
		return
	}
	view := dst.SubImage(g.view).(*ebiten.Image)
	at := func(r image.Rectangle) image.Rectangle { return r.Sub(image.Pt(0, c.monsterScroll)) }
	d := game.Dex[m.Species]
	sprite := at(g.sprite)
	inset(view, sprite)
	c.beast(view, m.Species, float64(sprite.Min.X), float64(sprite.Min.Y), 1, 0, false)
	name := at(g.name)
	titleFont.draw(view, name.Min.X, name.Min.Y, titleFont.fit(d.Name, name.Dx()), paper)
	level := at(g.level)
	lv := levelText(m.Level)
	bodyFont.draw(view, level.Max.X-bodyFont.width(lv), level.Min.Y, lv, gold)
	kind := at(g.kind)
	c.typeLabel(view, bodyFont, kind.Min.X, kind.Min.Y, d.Type, bodyFont.fit(typeName(d.Type), kind.Dx()-emblemBox-emblemGap), elemental(d.Type))

	hpTint := leaf
	if m.HP*3 < m.MaxHP() {
		hpTint = ember
	}
	label, value := profileXP(m)
	for _, k := range []struct {
		g            profileGauge
		label, value string
		v, total     int
		tint         color.RGBA
	}{
		{g.hp, "HP", hpNumbers(m.HP, m.MaxHP()), m.HP, m.MaxHP(), hpTint},
		{g.xp, label, value, m.XP, m.NextXP(), gold},
	} {
		r := at(k.g.label)
		smallFont.draw(view, r.Min.X, r.Min.Y, k.label, gold)
		r = at(k.g.value)
		bodyFont.draw(view, r.Max.X-bodyFont.width(k.value), r.Min.Y, k.value, paper)
		gauge(view, at(k.g.bar), k.v, k.total, k.tint)
	}

	r := at(g.movesTitle)
	titleFont.draw(view, r.Min.X, r.Min.Y, "Moves", gold)
	for i, id := range m.Moves() {
		k, mv := g.moves[i], game.Moves[id]
		inset(view, at(k.row))
		e := at(k.emblem)
		c.emblem(view, mv.Type, e.Min.X, e.Min.Y)
		r := at(k.name)
		titleFont.draw(view, r.Min.X, r.Min.Y, titleFont.fit(mv.Name, r.Dx()), paper)
		pp, tint := profilePP(m.PP[i], mv.PP), paper
		if m.PP[i] == 0 {
			tint = ember
		}
		r = at(k.pp)
		bodyFont.draw(view, r.Max.X-bodyFont.width(pp), r.Min.Y, pp, tint)
		r = at(k.detail)
		smallFont.draw(view, r.Min.X, r.Min.Y, smallFont.fit(profileMoveDetail(mv), r.Dx()), elemental(mv.Type))
	}

	r = at(g.originTitle)
	titleFont.draw(view, r.Min.X, r.Min.Y, "Origin", gold)
	tint := paper
	if m.Origin.Kind == game.OriginUnknown {
		tint = mist
	}
	bodyFont.paragraph(view, at(g.origin), originText(m.Origin), tint, 1000)
}

// rosterCard draws a monster's card in Party or Storage, like the battle's selection cards
// with the collection's sprite in front. The selected card is gold.
func (c *client) rosterCard(dst *ebiten.Image, k rosterCard, m game.Monster, cmd command, enabled, selected bool) {
	c.button(dst, k.card, "", cmd, enabled, selected)
	if dst == nil {
		return
	}
	pressed := enabled && c.input.pressed(button{k.card, cmd})
	if pressed {
		k = rosterCardLines(k.card.Add(image.Pt(0, 1)), uiFonts)
	}
	fg, level, numbers, label, alpha := buttonText(enabled, selected, pressed), gold, mist, gold, float32(1)
	if selected || pressed {
		level, numbers, label = ink, ink, ink
	} else if !enabled {
		level, label, alpha = mist, mist, .45
	}
	s := game.Dex[m.Species]
	c.beastAlpha(dst, m.Species, float64(k.sprite.Min.X), float64(k.sprite.Min.Y), rosterSpriteScale, 0, false, alpha)
	c.emblem(dst, s.Type, k.emblem.Min.X, k.emblem.Min.Y)
	lv := levelText(m.Level)
	titleFont.draw(dst, k.name.Min.X, k.name.Min.Y, titleFont.fit(s.Name, k.nameRoom(lv, uiFonts)), fg)
	smallFont.draw(dst, k.level.Max.X-smallFont.width(lv), k.level.Min.Y, lv, level)
	hp := hpNumbers(m.HP, m.MaxHP())
	hpBarLabeled(dst, barBeside(k.bar, k.hp.Max.X, hp, &smallFont.fontMetrics), m.HP, m.MaxHP(), label)
	if m.HP == 0 {
		hp = faintedLabel
		if !selected && !pressed {
			numbers = ember
		}
	}
	smallFont.draw(dst, k.hp.Max.X-smallFont.width(hp), k.hp.Min.Y, hp, numbers)
}

// tonicMenu is the battle or overworld Bag's picker for a healing or reviving item: Party's
// cards, with those the item can help enabled. Choosing one uses the item on it, whether or
// not it is out; Back returns to the Bag without using anything.
func (c *client) tonicMenu(dst *ebiten.Image, p *game.Player, working bool) {
	j := c.tonicItem
	item := game.Items[j]
	g := tonicGeometry(c.layout, item, uiFonts)
	menuPanel(dst, c.layout)
	heading := tonicHeading(item)
	titleFont.center(dst, box(g.heading.Min.X, g.heading.Min.Y, titleFont.width(heading), g.heading.Dy()), heading, gold)
	c.button(dst, g.back, "Back", named("back"), true, false)
	ok := itemTargets(item, p.Party)
	for i, m := range p.Party {
		c.rosterCard(dst, g.cards[i], m, action(game.ActItem, game.ItemTarget(j, m.ID)), working && p.Bag[j] > 0 && ok[i], false)
	}
	if dst == nil {
		return
	}
	c.itemIcon(dst, j, g.icon.Min.X, g.icon.Min.Y, 1)
	bodyFont.draw(dst, g.count.Min.X, g.count.Min.Y, tonicCount(item, p.Bag[j]), paper)
	smallFont.paragraph(dst, g.desc, item.Description(), mist, 1000)
	bodyFont.paragraph(dst, g.notice, c.said().text, gold, 1000)
}

// rosterSummary shows the selected monster's sprite, name, type and experience.
func (c *client) rosterSummary(dst *ebiten.Image, r image.Rectangle, m game.Monster) {
	if dst == nil {
		return
	}
	d := game.Dex[m.Species]
	c.beast(dst, m.Species, float64(r.Min.X), float64(r.Min.Y+(r.Dy()-rosterSpriteH+1)/2), rosterSpriteScale, 0, false)
	x := r.Min.X + rosterSpriteW + 3
	baseline := r.Min.Y + (r.Dy()-titleFont.cap-5)/2 + titleFont.cap
	titleFont.draw(dst, x, baseline-titleFont.ascent, d.Name, paper)
	xp := rosterXP(m)
	smallFont.draw(dst, r.Max.X-smallFont.width(xp), baseline-smallFont.ascent, xp, mist)
	gauge(dst, image.Rect(x, baseline+2, r.Max.X, baseline+7), m.XP, m.NextXP(), gold)
}

// mainMenu leads to the rider's collection, duel records, lessons, the guide and settings,
// and shows their progress through the game.
func (c *client) mainMenu(dst *ebiten.Image, p *game.Player, r image.Rectangle, y int, working bool) {
	g := mainMenuLayout(r, y, c.layout.wide, uiFonts)
	_, _, lesson := p.NextLesson()
	commands := []command{named("catalog"), named("records"), named("lessons"), named("guide"), named("settings")}
	for j, label := range mainMenuLabels {
		enabled, primary := true, false
		switch label {
		case "Duels":
			enabled = working
		case "Moves":
			enabled, primary = lesson, lesson
		}
		c.menuButton(dst, g.buttons[j], mainMenuIcons[j], label, commands[j], enabled, primary)
	}
	if dst != nil {
		c.progress(dst, g, p.Completion())
	}
}

// menuButton is one of Menu's destinations: a button with its icon left of its label.
func (c *client) menuButton(dst *ebiten.Image, r image.Rectangle, icon, label string, cmd command, enabled, primary bool) {
	content, t, ok := c.buttonFrame(dst, r, cmd, enabled, primary)
	if !ok {
		return
	}
	m := menuButtonFace(r, icon, label, uiFonts)
	shift := content.Min.Sub(r.Min)
	c.icon(dst, icon, m.icon.Min.X+shift.X, m.icon.Min.Y+shift.Y, t.text)
	for i, line := range m.lines {
		titleFont.draw(dst, m.text.Min.X+shift.X+(m.text.Dx()-titleFont.width(line))/2, m.text.Min.Y+shift.Y+i*titleFont.line(), line, t.text)
	}
}

// progress draws Menu's Progress panel: the overall percentage, then each category's
// count and bar, gold once complete.
func (c *client) progress(dst *ebiten.Image, g mainMenuRects, done game.Completion) {
	noticePanel(dst, g.panel)
	goldTab(dst, g.tab, progressTitle)
	big, rest := fmt.Sprintf("%d%%", done.Percent), " complete"
	w := 2*titleFont.width(big) + titleFont.width(rest)
	x, top := g.heading.Min.X+(g.heading.Dx()-w)/2, g.heading.Min.Y
	titleFont.drawScaled(dst, x, top-2*(titleFont.ascent-titleFont.cap), 2, big, gold)
	titleFont.draw(dst, x+2*titleFont.width(big), g.heading.Max.Y-titleFont.ascent, rest, paper)
	for i, t := range done.Tallies() {
		row := g.rows[i]
		tint := leaf
		if t.Count >= t.Total {
			tint = gold
		}
		s := iconSize(progressIcons[i])
		c.icon(dst, progressIcons[i], row.icon.Min.X+(row.icon.Dx()-s.X)/2, row.icon.Min.Y+(row.icon.Dy()-s.Y)/2, gold)
		titleFont.draw(dst, row.text.Min.X, row.text.Min.Y, progressLabels[i], paper)
		count := fmt.Sprintf("%d/%d", t.Count, t.Total)
		titleFont.draw(dst, row.text.Max.X-titleFont.width(count), row.text.Min.Y, count, tint)
		gauge(dst, row.bar, t.Count, t.Total, tint)
	}
}

// settingsMenu holds the browser's preferences and leads to the rider's appearance, own
// trainer profile and account.
func (c *client) settingsMenu(dst *ebiten.Image, p *game.Player, r image.Rectangle, y int, working bool) {
	rows := settingsLayout(r, y, c.layout.wide)
	sound, speed, pad := c.snd.label(), "1x", "Shown"
	if c.fast {
		speed = "2x"
	}
	if c.padHidden {
		pad = "Hidden"
	}
	text := "Standard"
	if c.autoRead {
		text = "Auto"
	}
	details := []string{sound, speed, text, pad, "Look, nickname", "Record, collection", "Discord, credits"}
	commands := []command{named("volume"), named("speed"), named("battle-text"), named("controls"), named("appearance"),
		action(game.ActDirectoryProfile, int(p.ID)), named("account")}
	for j, label := range settingsLabels {
		c.cell(dst, rows[j], label, details[j], commands[j], label != "My profile" || working, false)
	}
}

// guideMenu is the controls reference and badge summary, with a link to the illustrated guide.
func (c *client) guideMenu(dst *ebiten.Image, p *game.Player, r image.Rectangle, y int) {
	c.button(dst, guideHelp(r, uiFonts), helpLabel, named("docs"), true, false)
	keyboard, touch, badgesTitle, badges := guideLayout(r, y, uiFonts)
	bodyFont.paragraph(dst, keyboard, keyboardHelp, paper, 1000)
	bodyFont.paragraph(dst, touch, touchHelp, mist, 1000)
	earned := 0
	for _, won := range p.Badges {
		if won {
			earned++
		}
	}
	titleFont.draw(dst, r.Min.X, badgesTitle, fmt.Sprintf("Badges %d/%d", earned, len(game.BadgeNames)), gold)
	badgeElements := [...]game.Element{game.Water, game.Grass, game.Fire, game.Electric, game.Flying, game.Poison, game.Ice}
	for j, name := range game.BadgeNames {
		x, top := badges[j].Min.X, badges[j].Min.Y
		if p.Badges[j] {
			c.typeLabel(dst, smallFont, x, top, badgeElements[j], name, leaf)
			continue
		}
		// An unearned badge's emblem stays hidden until its gym is beaten.
		mark := box(x, top+smallFont.ascent+1-emblemBox, emblemBox, emblemBox)
		rounded(dst, mark, rim)
		rounded(dst, mark.Inset(1), deep)
		smallFont.draw(dst, x+emblemBox+emblemGap, top, name, mist)
	}
}

func (c *client) accountMenu(dst *ebiten.Image, p *game.Player, r image.Rectangle, y int) {
	l := accountLayout(r, y, c.menuNotice(dst, r), c.layout.wide, uiFonts)
	y = l.fields.Min.Y
	field := func(label, value string) {
		smallFont.draw(dst, l.fields.Min.X, y, label, mist)
		y += smallFont.line() + 1
		bodyFont.draw(dst, l.fields.Min.X, y, bodyFont.fit(value, l.fields.Dx()), paper)
		y += bodyFont.line() + 8
	}
	field("Rider name", p.Name)
	text := accountText
	if c.guest {
		field("Account", "Guest in this browser")
		text = guestAccountText
	} else {
		field("Discord account", cmp.Or(c.discord, "Unknown"))
	}
	diagnostics := "Diagnostics: off"
	if c.diag.enabled.Load() {
		diagnostics = "Diagnostics: on"
	}
	c.button(dst, l.diagnostics, diagnostics, named("diagnostics"), true, false)
	bodyFont.paragraph(dst, l.text, text, mist, 1000)
	c.button(dst, l.credits, "Artwork credits", named("credits"), true, false)
	if c.guest {
		c.button(dst, l.logout, "Link Discord", named("link"), true, true)
		return
	}
	label := "Log out"
	if c.signingOut.Load() {
		label = "Logging out…"
	}
	c.button(dst, l.logout, label, named("logout"), !c.signingOut.Load(), true)
}

// listRow is a selectable menu row with a name on the left and details on the right.
