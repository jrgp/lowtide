package server

import (
	"time"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

// tradeLife is how long a trade may sit unchanged before it is called off.
const tradeLife = 2 * time.Minute

// trade is an accepted offer to trade between two nearby riders. The initiator offers a
// monster first, the partner answers with one, then the initiator and the partner confirm
// the exact pair in that order. Any change of offer starts a new revision and voids both
// confirmations. Until it ends, both riders can do nothing else. Nothing changes hands
// until both have confirmed and the exchange is saved in one transaction.
type trade struct {
	peers     [2]*peer // The initiator, then the partner.
	id, rev   int
	offer     [2]int // Monster IDs; zero until chosen.
	confirmed [2]bool
	until     time.Time
}

func (t *trade) side(c *peer) int {
	if t.peers[0] == c {
		return 0
	}
	return 1
}

func (t *trade) view(side int) *protocol.TradeView {
	v := &protocol.TradeView{ID: t.id, Rev: t.rev, Partner: t.peers[1-side].presence(), Initiator: side == 0,
		Confirmed: [2]bool{t.confirmed[side], t.confirmed[1-side]}}
	if m, ok := t.peers[side].p.Monster(t.offer[side]); ok {
		v.Mine = &m
	}
	if m, ok := t.peers[1-side].p.Monster(t.offer[1-side]); ok {
		v.Theirs = &m
	}
	return v
}

func (t *trade) update() {
	for side, c := range t.peers {
		c.send(protocol.Message{Kind: protocol.Trade, Trade: t.view(side)})
	}
}

// end closes the trade for both riders, telling each why.
func (t *trade) end(reasons ...string) {
	for side, c := range t.peers {
		c.trade = nil
		c.send(protocol.Message{Kind: protocol.Trade, Error: reasons[min(side, len(reasons)-1)]})
	}
}

func (s *Server) startTrade(from, to *peer, id int, now time.Time) {
	t := &trade{peers: [2]*peer{from, to}, id: id, until: now.Add(tradeLife)}
	from.trade, to.trade = t, t
	t.update()
}

func (s *Server) tradeAct(c *peer, i protocol.Intent, now time.Time) {
	t := c.trade
	if t == nil || i.Turn != t.id {
		c.reject("That trade is no longer open.")
		return
	}
	side := t.side(c)
	partner := t.peers[1-side]
	switch i.Op {
	case game.ActTradeCancel:
		reasons := []string{"Trade canceled. Nothing was traded.", c.p.Name + " canceled the trade."}
		if side == 1 {
			reasons[0], reasons[1] = reasons[1], reasons[0]
		}
		t.end(reasons...)
	case game.ActTradeOffer:
		if side == 1 && t.offer[0] == 0 {
			c.reject("Wait for " + partner.p.Name + " to offer a monster first.")
			return
		}
		if i.Arg == 0 {
			c.reject(game.ErrTradeMonster.Error())
			return
		}
		if i.Arg == t.offer[side] {
			c.send(protocol.Message{Kind: protocol.Trade, Trade: t.view(side)})
			return
		}
		if !c.allowInteraction(now) {
			return
		}
		if err := game.CheckTrade(c.p, partner.p, i.Arg, t.offer[1-side]); err != nil {
			c.reject(err.Error())
			return
		}
		t.offer[side] = i.Arg
		t.rev++
		t.confirmed = [2]bool{}
		t.until = now.Add(tradeLife)
		t.update()
	case game.ActTradeConfirm:
		switch {
		case i.Arg != t.rev || t.offer[0] == 0 || t.offer[1] == 0:
			c.reject("The offers changed. Review the trade again.")
		case t.confirmed[side]:
			c.reject("You already confirmed this trade.")
		case side == 1 && !t.confirmed[0]:
			c.reject("Wait for " + partner.p.Name + " to confirm first.")
		case side == 0:
			t.confirmed[0], t.until = true, now.Add(tradeLife)
			t.update()
		default:
			t.confirmed[1] = true
			s.completeTrade(t)
		}
	}
}

// completeTrade exchanges the confirmed pair and saves both riders in one transaction
// before telling either of them; if anything fails, nothing changes hands.
func (s *Server) completeTrade(t *trade) {
	a, b := t.peers[0], t.peers[1]
	if !a.online() || !b.online() {
		t.end("A rider disconnected. Nothing was traded.")
		return
	}
	gave, _ := a.p.Monster(t.offer[0])
	got, _ := b.p.Monster(t.offer[1])
	na, nb := a.p.Clone(), b.p.Clone()
	// Each rider numbers their own monsters, so a traded monster gets its new owner's next ID.
	gaveTo, gotTo := nb.NextID, na.NextID
	if err := game.Trade(&na, &nb, t.offer[0], t.offer[1]); err != nil {
		t.end(err.Error() + " Nothing was traded.")
		return
	}
	if err := s.db.SaveTrade(a.saved, na, b.saved, nb); err != nil {
		s.log.Error("save trade", "trade_id", t.id, "player_a_id", a.p.ID, "player_b_id", b.p.ID, "err", err)
		t.end("The trade couldn't be saved. Nothing was traded.")
		return
	}
	a.p, b.p = na, nb
	// monster_a is the monster player A gave to player B; IDs are each owner's monster IDs.
	s.log.Info("trade completed", "trade_id", t.id, "player_a_id", a.p.ID, "player_a", a.p.Name, "player_b_id", b.p.ID, "player_b", b.p.Name,
		"monster_a_species", game.Dex[gave.Species].Name, "monster_a_level", gave.Level, "monster_a_id", gave.ID, "monster_a_new_id", gaveTo,
		"monster_b_species", game.Dex[got.Species].Name, "monster_b_level", got.Level, "monster_b_id", got.ID, "monster_b_new_id", gotTo)
	t.end("")
	names := [2]string{game.Dex[gave.Species].Name, game.Dex[got.Species].Name}
	for side, c := range t.peers {
		c.saved, c.dirty = c.p.Clone(), false
		c.state(&game.Result{Text: "Traded " + names[side] + " for " + names[1-side] + "!", Sound: "capture"})
	}
}
