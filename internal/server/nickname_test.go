package server

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

func nicknamePacket(t *testing.T, c *websocket.Conn, raw []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	require.NoError(t, c.Write(ctx, websocket.MessageBinary, raw))
}

func editNickname(t *testing.T, c *websocket.Conn, name string) {
	t.Helper()
	raw, err := protocol.Encode(protocol.Intent{Op: game.ActNickname, Nickname: name})
	require.NoError(t, err)
	nicknamePacket(t, c, raw)
}

func TestNicknameAcrossPlayersSignInsAndRestart(t *testing.T) {
	path, discord := filepath.Join(t.TempDir(), "world.db"), newFakeDiscord(t)
	w := startWorld(t, path, discord)
	aCookie, bCookie := w.login(ana), w.login(ben)
	a, b := w.dial(aCookie), w.dial(bCookie)
	p, rival := next(t, a, protocol.State).Player, next(t, b, protocol.State).Player
	assert.Equal(t, "Ana Lopez", p.Name)
	assert.Equal(t, "ben", rival.Name)
	send(t, a, game.ActStarter, 0, 0)
	send(t, b, game.ActStarter, 0, 0)
	next(t, a, protocol.State)
	next(t, b, protocol.State)

	nicknamePacket(t, a, []byte{0x93, game.ActNickname, 0, 0})
	assert.Contains(t, next(t, a, protocol.Error).Error, "Invalid gameplay packet")
	editNickname(t, a, "  wrong ")
	assert.NotEmpty(t, next(t, a, protocol.TrainerName).Error)
	send(t, a, game.ActResync, 0, 0)
	assert.Equal(t, p.Name, next(t, a, protocol.State).Player.Name)

	send(t, a, game.ActChallenge, int(rival.ID), 0)
	offer := next(t, b, protocol.Invite).Challenge
	require.NotNil(t, offer)
	assert.Equal(t, p.Name, offer.Rider.Name)
	editNickname(t, a, rival.Name) // Two riders can present the same name.
	want := &protocol.NameChange{ID: p.ID, Name: rival.Name}
	assert.Equal(t, want, next(t, a, protocol.TrainerName).Name)
	assert.Equal(t, want, next(t, b, protocol.TrainerName).Name)
	send(t, b, game.ActAccept, int(p.ID), offer.ID)
	duelState := next(t, b, protocol.State).Player
	duel := duelState.Battle
	require.NotNil(t, duel)
	assert.Equal(t, p.ID, duel.OpponentID)
	assert.Equal(t, "Duel · ben", duel.Title)
	sendDuel(t, b, game.ActFlee, 0, duelState.Turn, duel.MatchID)
	finished := next(t, b, protocol.State).Result.Duel
	assert.Equal(t, rival.Name, finished.Opponent)
	assert.Equal(t, p.ID, finished.OpponentID)
	a.CloseNow()
	b.CloseNow()
	w.stop()

	w = startWorld(t, path, discord)
	a = w.dial(aCookie)
	assert.Equal(t, rival.Name, next(t, a, protocol.State).Player.Name)
	a.CloseNow()
	renamed := ana
	renamed.GlobalName, renamed.Username = "Captain Ana", "new_handle"
	a = w.dial(w.login(renamed))
	defer a.CloseNow()
	resumed := next(t, a, protocol.State).Player
	assert.Equal(t, p.ID, resumed.ID)
	assert.Equal(t, rival.Name, resumed.Name)
	b = w.dial(bCookie)
	defer b.CloseNow()
	next(t, b, protocol.State)
	send(t, a, game.ActResetNickname, 0, 0)
	want.Name = "Captain Ana"
	assert.Equal(t, want, next(t, a, protocol.TrainerName).Name)
	assert.Equal(t, want, next(t, b, protocol.TrainerName).Name)
	send(t, b, game.ActDirectoryProfile, int(p.ID), 0)
	profile := next(t, b, protocol.TrainerProfile).Profile
	require.NotNil(t, profile)
	assert.Equal(t, want.Name, profile.Name)
	history := ask(t, w, b, rival.ID, game.ActHistory, int(p.ID), page(0, 6, 0), protocol.DuelHistory).History
	require.Len(t, history.Duels, 1)
	assert.Equal(t, p.ID, history.Duels[0].Opponent)
	assert.Equal(t, want.Name, history.Duels[0].OpponentName)
	assert.Equal(t, want.Name, history.Rival.Name)
	detail := ask(t, w, b, rival.ID, game.ActDuelDetail, int(history.Duels[0].ID), 0, protocol.DuelDetail).Detail
	assert.Equal(t, want.Name, detail.Sides[1].Name)
	assert.Equal(t, p.ID, detail.Sides[1].Player)
	assert.Equal(t, p.ID, detail.Opponent)

	a.CloseNow()
	renamed.GlobalName = ""
	a = w.dial(w.login(renamed))
	defer a.CloseNow()
	assert.Equal(t, "Captain Ana", next(t, a, protocol.State).Player.Name, "relogin never renames a rider")
	send(t, a, game.ActResetNickname, 0, 0)
	want.Name = renamed.Username
	assert.Equal(t, want, next(t, a, protocol.TrainerName).Name)
}
