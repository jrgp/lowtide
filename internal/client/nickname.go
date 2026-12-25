//go:build js && wasm

package client

import (
	"syscall/js"
	"time"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

func (c *client) nicknameStatus(text string) {
	c.nicknameFeedback = text
	js.Global().Get("lowtideNickname").Call("announce", text)
}

func (c *client) nicknameInput() bool {
	for _, b := range c.input.buttons {
		if b.name == "nickname" {
			c.nicknameVisible = true
			r, reset, size := b.box, customizationGeometry(c.layout).reset, c.layout.bounds.Size()
			bridge := js.Global().Get("lowtideNickname")
			result := bridge.Call("sync", c.p.Name, r.Min.X, r.Min.Y, r.Dx(), r.Dy(),
				reset.Min.X, reset.Min.Y, reset.Dx(), reset.Dy(), size.X, size.Y)
			switch result.Type() {
			case js.TypeString:
				c.submitNickname(protocol.Intent{Op: game.ActNickname, Nickname: result.String()})
				return true
			case js.TypeBoolean:
				c.submitNickname(protocol.Intent{Op: game.ActResetNickname})
				return true
			}
			return bridge.Call("active").Bool()
		}
	}
	if c.nicknameVisible {
		js.Global().Get("lowtideNickname").Call("hide")
		c.nicknameVisible = false
	}
	return false
}

func (c *client) submitNickname(i protocol.Intent) {
	if c.wire == nil || c.p == nil || c.panel != "appearance" || !c.awaiting.IsZero() {
		return
	}
	if i.Op == game.ActNickname {
		if err := game.ValidateNickname(i.Nickname); err != nil {
			c.nicknameStatus(err.Error())
			return
		}
	}
	select {
	case c.out <- i:
		c.awaiting = c.now.Add(5 * time.Second)
		c.nicknameStatus("Saving nickname…")
	default:
		c.nicknameStatus("Connection busy. Try again.")
	}
}

func (c *client) applyNickname(change protocol.NameChange) {
	id, name := change.ID, change.Name
	player := func(p *game.Player) {
		if p != nil {
			if p.ID == id {
				p.Name = name
			}
			if p.Battle != nil && p.Battle.Duel && p.Battle.OpponentID == id {
				p.Battle.Title = "Duel · " + name
			}
		}
	}
	if c.p != nil && c.p.ID == id {
		c.awaiting = time.Time{}
		c.nicknameStatus("Nickname saved.")
	}
	player(c.p)
	player(c.view.shown)
	for _, step := range c.view.steps {
		player(step.show)
	}
	if a, ok := c.actors[id]; ok {
		a.Name = name
		c.actors[id] = a
	}
	presence := func(p *protocol.Presence) {
		if p.ID == id {
			p.Name = name
		}
	}
	for i := range c.riders {
		presence(&c.riders[i])
	}
	if c.directory != nil {
		for i := range c.directory.Riders {
			presence(&c.directory.Riders[i])
		}
	}
	if c.profile != nil {
		presence(&c.profile.Presence)
	}
	if c.trade != nil {
		presence(&c.trade.Partner)
	}
	if c.invite != nil {
		presence(&c.invite.Rider)
	}
	if c.duelResult != nil && c.duelResult.OpponentID == id {
		c.duelResult.Opponent = name
	}
	rival := func(r *game.Rival) {
		if r != nil && r.ID == id {
			r.Name = name
		}
	}
	if c.records != nil {
		for i := range c.records.Rivals {
			rival(&c.records.Rivals[i])
		}
	}
	if c.history != nil {
		rival(c.history.Rival)
		for i := range c.history.Duels {
			e := &c.history.Duels[i]
			if e.Opponent == id {
				e.OpponentName = name
			}
		}
	}
	if c.detail != nil {
		if c.detail.Opponent == id {
			c.detail.OpponentName = name
		}
		for i := range c.detail.Sides {
			if c.detail.Sides[i].Player == id {
				c.detail.Sides[i].Name = name
			}
		}
	}
}
