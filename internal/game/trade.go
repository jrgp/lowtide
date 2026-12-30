package game

import "errors"

var (
	ErrTradeBattle    = errors.New("Finish your battle before trading.")
	ErrTradeMonster   = errors.New("That monster is no longer available to trade.")
	ErrTradeConscious = errors.New("Both riders must keep a conscious monster in their Party.")
)

// Monster returns the player's monster with the given ID from the Party or Storage.
func (p Player) Monster(id int) (Monster, bool) {
	if m := p.monster(id); m != nil {
		return *m, true
	}
	return Monster{}, false
}

func (p *Player) monster(id int) *Monster {
	if i := find(p.Party, id); i >= 0 {
		return &p.Party[i]
	}
	if i := find(p.Storage, id); i >= 0 {
		return &p.Storage[i]
	}
	return nil
}

// CheckTrade reports why a's monster aID can't be exchanged for b's monster bID, or nil.
// A zero ID checks only the other side's offer.
func CheckTrade(a, b Player, aID, bID int) error {
	if a.Battle != nil || b.Battle != nil {
		return ErrTradeBattle
	}
	ma, mb := a.monster(aID), b.monster(bID)
	if aID != 0 && ma == nil || bID != 0 && mb == nil {
		return ErrTradeMonster
	}
	if ma != nil && mb != nil && (!keepsConscious(a, aID, *mb) || !keepsConscious(b, bID, *ma)) {
		return ErrTradeConscious
	}
	return nil
}

// keepsConscious reports whether p's Party still has a conscious monster after giving
// away monster give and receiving got in its place.
func keepsConscious(p Player, give int, got Monster) bool {
	for _, m := range p.Party {
		if m.ID == give {
			m = got
		}
		if m.HP > 0 {
			return true
		}
	}
	return false
}

// Trade exchanges a's monster aID for b's monster bID. Each received monster takes the
// given one's place in the Party or Storage, so neither side needs more room, and gets
// a fresh ID from its new owner and an origin naming its previous rider as they are now.
// Everything else about it, from its level, XP and HP to its moves and their PP, travels
// with it. Each new owner's collection records the species; the collection entries for
// the monster given away remain.
func Trade(a, b *Player, aID, bID int) error {
	if aID == 0 || bID == 0 {
		return ErrTradeMonster
	}
	if err := CheckTrade(*a, *b, aID, bID); err != nil {
		return err
	}
	ma, mb := a.monster(aID), b.monster(bID)
	give, got := *ma, *mb
	got.ID, give.ID = a.NextID, b.NextID
	got.Origin, give.Origin = Origin{Kind: OriginTraded, From: b.Name}, Origin{Kind: OriginTraded, From: a.Name}
	a.NextID++
	b.NextID++
	*ma, *mb = got, give
	a.recordCapture(got.Species)
	b.recordCapture(give.Species)
	return nil
}
