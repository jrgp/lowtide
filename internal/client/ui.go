//go:build js && wasm

package client

import (
	"fmt"
	"html"
	"strconv"
	"strings"
	"syscall/js"
	"time"

	"lowtide/internal/game"
)

func (c *client) element(id string) js.Value { return c.doc.Call("getElementById", id) }

func (c *client) on(v js.Value, event string, fn func(js.Value)) {
	v.Call("addEventListener", event, js.FuncOf(func(_ js.Value, args []js.Value) any { fn(args[0]); return nil }))
}

func (c *client) canvasEvents(canvas js.Value) {
	c.on(canvas, "keydown", func(event js.Value) {
		if event.Get("key").String() == "Tab" {
			// Ebitengine captures canvas keys, including Tab.
			id := "controls"
			if c.p == nil || len(c.p.Party) == 0 {
				id = "overlay"
			} else if c.p.Battle != nil || c.panel != "" {
				id = "panel"
			}
			if first := c.element(id).Call("querySelector", "button:not(:disabled)"); first.Truthy() {
				first.Call("focus")
			}
		} else {
			c.unlocked = true
		}
	})
}

func (c *client) bind() {
	shell := c.element("shell")
	c.on(shell, "click", func(e js.Value) {
		b := e.Get("target").Call("closest", "button")
		if !b.Truthy() {
			return
		}
		c.unlocked = true
		d := b.Get("dataset")
		if d.Get("ui").Truthy() {
			c.ui(d.Get("ui").String())
			return
		}
		if d.Get("op").Truthy() {
			op, _ := strconv.Atoi(d.Get("op").String())
			arg, _ := strconv.Atoi(d.Get("arg").String())
			c.send(op, arg)
		} else if d.Get("dir").Truthy() && e.Get("detail").Int() == 0 {
			dir, _ := strconv.Atoi(d.Get("dir").String())
			c.send(game.ActMove, dir)
		}
	})
	c.on(shell, "pointerdown", func(e js.Value) {
		b := e.Get("target").Call("closest", "[data-dir]")
		if !b.Truthy() {
			return
		}
		e.Call("preventDefault")
		c.clearPointer()
		c.unlocked = true
		c.dirButton = b
		c.pointer = e.Get("pointerId").Int()
		c.selected, _ = strconv.Atoi(b.Get("dataset").Get("dir").String())
		c.lastPointer = time.Now()
		b.Call("setPointerCapture", c.pointer)
		b.Get("classList").Call("add", "held")
		c.send(game.ActMove, c.selected)
	})
	for _, event := range []string{"pointerup", "pointercancel", "lostpointercapture"} {
		c.on(shell, event, func(e js.Value) {
			if e.Get("pointerId").Int() == c.pointer {
				c.clearPointer()
			}
		})
	}
	c.on(js.Global(), "blur", func(js.Value) { c.clearPointer() })
	c.on(c.doc, "visibilitychange", func(js.Value) { c.clearPointer() })
}

func (c *client) clearPointer() {
	if c.dirButton.Truthy() {
		c.dirButton.Get("classList").Call("remove", "held")
	}
	c.dirButton = js.Undefined()
	c.selected, c.pointer = -1, -1
}

func (c *client) say(text string) {
	c.element("notice").Set("textContent", text)
	c.noticeUntil = time.Now().Add(13 * time.Second)
}

func (c *client) ui(name string) {
	if name == "mute" {
		c.muted = !c.muted
		c.sound = ""
		text := "Sound on"
		if c.muted {
			text = "Sound off"
			if c.playing != nil {
				c.playing.Pause()
			}
		}
		btn := c.element("mute")
		btn.Set("textContent", text)
		btn.Call("setAttribute", "aria-pressed", strconv.FormatBool(!c.muted))
		if !c.muted {
			c.sound = "select"
		}
		return
	}
	if c.p == nil || len(c.p.Party) == 0 {
		return
	}
	if c.p.Battle != nil {
		switch name {
		case "moves", "items", "switch":
			c.sub = name
			c.renderUI()
		}
		return
	}
	switch name {
	case "talk":
		c.send(game.ActTalk, 0)
		c.doc.Call("querySelector", "canvas").Call("focus")
		return
	case "party", "bag", "help", "storage":
		c.panel = name
	case "close":
		c.panel = ""
		c.doc.Call("querySelector", "canvas").Call("focus")
	}
	c.clearPointer()
	c.renderUI()
}

func button(label string, op, arg int, disabled bool) string {
	flag := ""
	if disabled {
		flag = " disabled"
	}
	return fmt.Sprintf(`<button data-op="%d" data-arg="%d"%s>%s</button>`, op, arg, flag, label)
}

func uiButton(name, label string) string {
	return fmt.Sprintf(`<button data-ui="%s">%s</button>`, name, label)
}

func icon(item int) string {
	return fmt.Sprintf(`<span class="icon" aria-hidden="true" style="--item:%d"></span>`, item)
}

func (c *client) renderInvite() {
	el := c.element("invite")
	el.Set("hidden", c.invite == nil)
	if c.invite == nil {
		el.Set("textContent", "")
		return
	}
	el.Set("innerHTML", fmt.Sprintf(`<div class="panel-title"><strong>%s challenges you!</strong></div><div class="grid">%s%s</div>`,
		html.EscapeString(c.invite.Name), button("Accept duel", game.ActAccept, int(c.invite.ID), false), button("Decline", game.ActDecline, int(c.invite.ID), false)))
}

func bar(class string, value, total int) string {
	return fmt.Sprintf(`<span class="bar %s" role="progressbar" aria-label="%s" aria-valuenow="%d" aria-valuemax="%d"><span style="width:%d%%"></span></span>`, class, class, value, total, 100*value/max(1, total))
}

func battleCard(class string, m game.Monster) string {
	xp := ""
	if class == "ally" && m.Level < game.MaxLevel {
		xp = bar("xp", m.XP, m.NextXP())
	}
	return fmt.Sprintf(`<div class="card %s"><div class="rowless"><b>%s</b> · Lv.%d</div>%s%d / %d HP%s</div>`, class, game.Dex[m.Species].Name, m.Level, bar("hp", m.HP, m.MaxHP()), m.HP, m.MaxHP(), xp)
}

func (c *client) renderUI() {
	p := c.p
	active := len(p.Party) > 0
	fighting := p.Battle != nil
	c.element("location").Set("hidden", !active || fighting)
	c.element("overlay").Set("hidden", active)
	c.element("controls").Set("hidden", !active || fighting || c.panel != "")
	panel := c.element("panel")
	panel.Set("hidden", !active || (!fighting && c.panel == ""))
	c.element("identity").Set("textContent", p.Name)
	if !active {
		var s strings.Builder
		s.WriteString(`<div class="intro"><small>DEL MAR · COASTAL LEAGUE</small><h1>Choose a starter</h1><div class="starters">`)
		for i := range 3 {
			d := game.Dex[i]
			label := fmt.Sprintf(`<img alt="" src="%s"><b>%s</b><small>%s</small>`, c.assetPath(fmt.Sprintf("beast-%d.png", i)), d.Name, game.Elements[d.Type])
			s.WriteString(button(label, game.ActStarter, i, false))
		}
		s.WriteString(`</div></div>`)
		c.element("overlay").Set("innerHTML", s.String())
		return
	}
	if fighting {
		c.battleUI()
		return
	}
	c.element("battle-hud").Set("textContent", "")
	if c.panel == "" {
		panel.Set("textContent", "")
		return
	}
	var s strings.Builder
	title := map[string]string{"party": "Your party", "bag": "Your bag", "shop": "Supply shop", "help": "Coastal League guide", "storage": "Monster storage"}[c.panel]
	fmt.Fprintf(&s, `<div class="panel-title"><strong>%s</strong>%s</div>`, title, uiButton("close", "Close"))
	switch c.panel {
	case "party", "storage":
		list := p.Party
		if c.panel == "storage" {
			list = p.Storage
			s.WriteString(uiButton("party", "Party"))
		} else {
			fmt.Fprintf(&s, `<div class="panel-title"><small>%d / %d in party</small>%s</div>`, len(p.Party), game.PartyMax, uiButton("storage", fmt.Sprintf("Storage (%d)", len(p.Storage))))
		}
		if len(list) == 0 {
			s.WriteString(`<p>No monsters here yet.</p>`)
		}
		for i, m := range list {
			d := game.Dex[m.Species]
			fmt.Fprintf(&s, `<div class="row"><img alt="" src="%s"><strong title="%s">%s <small>Lv.%d · %d/%d HP%s</small></strong>`, c.assetPath(fmt.Sprintf("beast-%d.png", m.Species)), html.EscapeString(d.Description), d.Name, m.Level, m.HP, m.MaxHP(), map[bool]string{true: " · Lead"}[i == 0 && c.panel == "party"])
			if c.panel == "storage" {
				s.WriteString(button("Withdraw", game.ActWithdraw, m.ID, len(p.Party) >= game.PartyMax))
			} else {
				if i != 0 {
					s.WriteString(button("Lead", game.ActLead, m.ID, m.HP == 0))
				}
				s.WriteString(button("Store", game.ActDeposit, m.ID, len(list) <= 1))
				s.WriteString(button("Tonic", game.ActUse, m.ID, p.Bag[2] == 0 || m.HP == 0 || m.HP == m.MaxHP()))
			}
			if m.Level < game.MaxLevel {
				s.WriteString(bar("xp", m.XP, m.NextXP()))
			}
			s.WriteString(`</div>`)
		}
	case "bag", "shop":
		fmt.Fprintf(&s, `<p class="guide">Cash: <b>$%d</b></p>`, p.Money)
		for i, item := range game.Items {
			fmt.Fprintf(&s, `<div class="row">%s<strong>%s <small>×%d</small></strong>`, icon(i), item.Name, p.Bag[i])
			if c.panel == "shop" {
				s.WriteString(button(fmt.Sprintf("Buy $%d", item.Price), game.ActBuy, i, p.Money < item.Price || p.Bag[i] >= 99))
			}
			s.WriteString(`</div>`)
		}
		s.WriteString(`<small>Use snares in wild battles. Use tonics in battle or from your Party.</small>`)
	case "help":
		s.WriteString(`<p class="guide">Walk with the arrows or WASD (click the scene first). Use Talk or E next to a neighbor. P opens Party; B opens Bag.</p><p class="guide">Follow the east road through three routes to Key Largo, Palmetto, and Mesa Vista. Wild monsters hide in tall grass. Weaken them before throwing a snare. Nurses heal for free.</p><div class="row"><strong>Gym badges</strong>`)
		for i, name := range [...]string{"Water", "Grass", "Fire"} {
			if p.Badges[i] {
				fmt.Fprintf(&s, `<span>%s ✓</span>`, name)
			} else {
				fmt.Fprintf(&s, `<small>%s —</small>`, name)
			}
		}
		s.WriteString(`</div>`)
		s.WriteString(`<div class="row"><strong>Nearby trainers</strong></div>`)
		found := false
		for id, a := range c.actors {
			if id != p.ID && game.Nearby(a.Pos, p.Pos, 5) {
				fmt.Fprintf(&s, `<div class="row"><strong>%s</strong>%s</div>`, html.EscapeString(a.Name), button("Challenge", game.ActChallenge, int(id), false))
				found = true
			}
		}
		if !found {
			s.WriteString(`<small>Stand close to another rider before opening the guide to challenge them.</small>`)
		}
	}
	panel.Set("innerHTML", s.String())
}

func (c *client) battleUI() {
	p, b := c.p, c.p.Battle
	active, foe := p.Party[b.Active], b.Foes[b.Enemy]
	c.element("battle-hud").Set("innerHTML", battleCard("foe", foe)+battleCard("ally", active))
	var s strings.Builder
	info := fmt.Sprintf("%d / %d opponent", b.Enemy+1, len(b.Foes))
	if b.Duel {
		info = "Friendly match"
	}
	fmt.Fprintf(&s, `<div class="panel-title"><strong>%s</strong><small>%s</small></div><div class="log" aria-live="polite">%s</div><div class="grid moves">`, html.EscapeString(b.Title), info, html.EscapeString(strings.Join(b.Log, " ")))
	sub := c.sub
	if active.HP == 0 {
		sub = "switch"
	}
	if b.Waiting {
		s.WriteString(`<small>Waiting for the other trainer…</small>`)
	} else {
		switch sub {
		case "items":
			for i, item := range game.Items {
				if !b.Wild && item.Catch > 0 {
					continue
				}
				s.WriteString(button(fmt.Sprintf("%s ×%d", item.Name, p.Bag[i]), game.ActItem, i, p.Bag[i] == 0 || i == 2 && active.HP == active.MaxHP()))
			}
		case "switch":
			for i, m := range p.Party {
				s.WriteString(button(fmt.Sprintf(`%s<small>Lv.%d · %d/%d HP</small>`, game.Dex[m.Species].Name, m.Level, m.HP, m.MaxHP()), game.ActSwitch, m.ID, i == b.Active || m.HP == 0))
			}
		default:
			canMove := false
			for i, id := range active.Moves() {
				mv := game.Moves[id]
				canMove = canMove || active.PP[i] > 0
				s.WriteString(button(fmt.Sprintf(`%s<small>%s · %d/%d uses</small>`, mv.Name, game.Elements[mv.Type], active.PP[i], mv.PP), game.ActAttack, i, active.PP[i] == 0))
			}
			if !canMove {
				s.WriteString(button("Struggle", game.ActAttack, 4, false))
			}
		}
	}
	s.WriteString(`</div><div class="tabs">`)
	if active.HP > 0 {
		for _, tab := range [...]struct{ key, name string }{{"moves", "Moves"}, {"items", "Items"}, {"switch", "Switch"}} {
			if !b.Waiting && sub != tab.key && (!b.Duel || tab.key != "items") {
				s.WriteString(uiButton(tab.key, tab.name))
			}
		}
		if b.Wild {
			s.WriteString(button("Run", game.ActFlee, 0, false))
		}
	}
	if b.Duel {
		s.WriteString(button("Forfeit", game.ActFlee, 0, false))
	}
	s.WriteString(`</div>`)
	c.element("panel").Set("innerHTML", s.String())
}
