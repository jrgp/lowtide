//go:build js && wasm

package client

import (
	"fmt"
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

// tradeUpdate applies the server's view of the rider's trade; nil closes it, with why.
// A new trade opens the offering rider's monster picker; a new offer of theirs closes it.
func (c *client) tradeUpdate(v *protocol.TradeView, reason string) {
	old := c.trade
	c.trade = v
	if v != nil {
		// The trade's own status line says what changed; drop older notices.
		c.notice = line{}
	}
	switch {
	case v == nil:
		if old != nil {
			c.panel, c.page, c.selected = "", 0, -1
		}
	case old == nil || old.ID != v.ID:
		c.invite = nil
		c.closeAtlas()
		c.panel, c.page, c.selected = "", 0, -1
		if v.Initiator && v.Mine == nil {
			c.panel = "party"
		}
	case v.Mine != nil && (old.Mine == nil || old.Mine.ID != v.Mine.ID):
		c.panel, c.page, c.selected = "", 0, -1
	}
	if reason != "" {
		c.say("", reason)
		c.cue("error")
	}
}

// tradeMenu is a trade's review screen: what the rider gives and receives, whose turn it
// is, and the buttons to pick a monster, confirm or cancel.
func (c *client) tradeMenu(dst *ebiten.Image, working bool) {
	t := *c.trade
	g := tradeGeometry(c.layout, uiFonts)
	menuPanel(dst, c.layout)
	titleFont.draw(dst, g.title.Min.X, g.title.Min.Y+(g.title.Dy()-titleFont.line())/2, titleFont.fit("Trade with "+t.Partner.Name, g.title.Dx()), gold)
	c.button(dst, g.cancel, "Cancel", action(game.ActTradeCancel, t.ID), working, false)
	bodyFont.paragraph(dst, g.status, tradeStatus(t), paper, 1000)
	c.tradeCard(dst, g.cards[0], "You give", ember, t.Mine, t.Confirmed[0], "Not chosen yet")
	c.tradeCard(dst, g.cards[1], "You receive", leaf, t.Theirs, t.Confirmed[1], "Waiting for "+t.Partner.Name)
	label := "Pick monster"
	if t.Mine != nil {
		label = "Change offer"
	}
	c.button(dst, g.offer, label, named("party"), working && tradeCanOffer(t), t.Mine == nil && tradeCanOffer(t))
	c.button(dst, g.confirm, "Confirm trade", action(game.ActTradeConfirm, t.Rev), working && tradeCanConfirm(t), tradeCanConfirm(t))
	bodyFont.paragraph(dst, g.notice, c.said().text, gold, 1000)
}

// tradeCard shows one side's offered monster: its sprite, type, name, level, HP and moves.
func (c *client) tradeCard(dst *ebiten.Image, k tradeCard, label string, tint color.RGBA, m *game.Monster, confirmed bool, missing string) {
	if dst == nil {
		return
	}
	rounded(dst, k.card, tint)
	rounded(dst, k.card.Inset(1), deep)
	smallFont.draw(dst, k.label.Min.X, k.label.Min.Y, label, tint)
	if confirmed {
		smallFont.draw(dst, k.label.Max.X-smallFont.width("Confirmed"), k.label.Min.Y, "Confirmed", leaf)
	}
	if m == nil {
		bodyFont.draw(dst, k.sprite.Min.X, k.sprite.Min.Y+8, bodyFont.fit(missing+"...", k.card.Dx()-12), mist)
		return
	}
	s := game.Dex[m.Species]
	c.beast(dst, m.Species, float64(k.sprite.Min.X), float64(k.sprite.Min.Y), k.scale, 0, false)
	c.emblem(dst, s.Type, k.emblem.Min.X, k.emblem.Min.Y)
	titleFont.draw(dst, k.name.Min.X, k.name.Min.Y, titleFont.fit(s.Name, k.name.Dx()), paper)
	lv := levelText(m.Level)
	smallFont.draw(dst, k.level.Max.X-smallFont.width(lv), k.level.Min.Y, lv, gold)
	hp := hpNumbers(m.HP, m.MaxHP())
	hpBarLabeled(dst, barBeside(k.bar, k.hp.Max.X, hp, &smallFont.fontMetrics), m.HP, m.MaxHP(), gold)
	if m.HP == 0 {
		hp = faintedLabel
	}
	smallFont.draw(dst, k.hp.Max.X-smallFont.width(hp), k.hp.Min.Y, hp, mist)
	for slot, id := range m.Moves() {
		if slot >= len(k.moves) {
			break
		}
		r, move := k.moves[slot], game.Moves[id]
		c.typeLabel(dst, smallFont, r.Min.X, r.Min.Y, move.Type, move.Name, paper)
		if k.pp {
			pp := fmt.Sprintf("%d/%d", m.PP[slot], move.PP)
			smallFont.draw(dst, r.Max.X-smallFont.width(pp), r.Min.Y, pp, mist)
		}
	}
}
