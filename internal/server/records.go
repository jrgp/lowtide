package server

import (
	"database/sql"
	"errors"
	"time"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
	"lowtide/internal/storage"
)

// records answers requests for the rider's own duel history. Every query is scoped to the
// requesting rider, so detailed history is only ever visible to its participants.
func (s *Server) records(c *peer, i protocol.Intent, now time.Time) {
	if now.Before(c.nextRecords) {
		c.reject("Wait a moment before trying again.")
		return
	}
	c.nextRecords = now.Add(200 * time.Millisecond)
	q := protocol.ParsePage(i.Turn)
	offset := q.Page * q.Size
	var msg protocol.Message
	var err error
	switch i.Op {
	case game.ActRecords:
		if q.Option > storage.ByWinRate {
			c.reject("Unknown rival order.")
			return
		}
		page := &protocol.RecordPage{Earlier: c.p.EarlierDuels, Query: q}
		page.Record, err = s.db.Record(c.p.ID, 0)
		if err == nil {
			page.Rivals, page.More, err = s.db.Rivals(c.p.ID, q.Option, offset, q.Size)
		}
		msg = protocol.Message{Kind: protocol.BattleRecord, Records: page}
	case game.ActHistory:
		page := &protocol.HistoryPage{Query: q}
		opponent := int64(i.Arg)
		if opponent != 0 {
			var rival game.Rival
			if rival, err = s.db.Rival(c.p.ID, opponent); errors.Is(err, sql.ErrNoRows) {
				c.reject("That rider doesn't exist.")
				return
			}
			page.Rival = &rival
		}
		var result *int
		if q.Option != protocol.AllResults {
			r := map[int]int{protocol.Wins: game.DuelWon, protocol.Losses: game.DuelLost, protocol.Draws: game.DuelDrawn}[q.Option]
			result = &r
		}
		if err == nil {
			page.Duels, page.More, err = s.db.History(c.p.ID, opponent, result, offset, q.Size)
		}
		msg = protocol.Message{Kind: protocol.DuelHistory, History: page}
	case game.ActDuelDetail:
		var d game.DuelDetail
		if d, err = s.db.DuelDetail(c.p.ID, int64(i.Arg)); errors.Is(err, sql.ErrNoRows) {
			c.reject("That duel isn't in your history.")
			return
		}
		msg = protocol.Message{Kind: protocol.DuelDetail, Detail: &d}
	}
	if err != nil {
		s.log.Error("load duel history", "player_id", c.p.ID, "err", err)
		c.reject("Couldn't load your battle history. Try again.")
		return
	}
	c.send(msg)
}
