package game

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func trader(nextID int, party, storage []Monster) Player {
	p := NewPlayer()
	p.Party, p.Storage, p.NextID = party, storage, nextID
	p.BackfillCollection()
	return p
}

func TestTradeExchangesMonstersInPlace(t *testing.T) {
	gift := createMonster(2, 70, 23)
	gift.XP, gift.HP, gift.PP = 41, 9, [4]int{1, 2, 0, 3}
	gift.Learned = [4]int{5, 9, 0, 0}
	gift.Pending = 1 << 7
	gift.Origin = Origin{Kind: OriginCaught, Map: 1}
	a := trader(4, []Monster{createMonster(1, 0, 5), gift}, nil)
	got := createMonster(7, 3, 8)
	b := trader(12, []Monster{createMonster(1, 1, 5)}, []Monster{createMonster(6, 2, 4), got})
	a.Name, b.Name = "Ana", "Ben"
	require.False(t, a.CaughtSpecies(3))
	require.False(t, b.CaughtSpecies(70))

	require.NoError(t, Trade(&a, &b, 2, 7))

	got.ID, gift.ID = 4, 12
	got.Origin, gift.Origin = Origin{Kind: OriginTraded, From: "Ben"}, Origin{Kind: OriginTraded, From: "Ana"}
	assert.Equal(t, []Monster{createMonster(1, 0, 5), got}, a.Party, "the received monster takes the given one's Party slot")
	assert.Equal(t, []Monster{createMonster(6, 2, 4), gift}, b.Storage, "and its Storage slot")
	assert.Equal(t, 5, a.NextID)
	assert.Equal(t, 13, b.NextID)
	assert.True(t, a.CaughtSpecies(3) && a.SeenSpecies(3), "the new species joins the collection")
	assert.True(t, b.CaughtSpecies(70))
	assert.True(t, a.CaughtSpecies(70), "the species traded away stays in the collection")
	assert.True(t, b.CaughtSpecies(2))
}

func TestTradeRejectsWhatCannotBeExchanged(t *testing.T) {
	fainted := createMonster(2, 4, 9)
	fainted.HP = 0
	a := trader(3, []Monster{createMonster(1, 0, 5)}, nil)
	b := trader(3, []Monster{createMonster(1, 1, 5), fainted}, nil)
	before, other := a.Clone(), b.Clone()

	assert.ErrorIs(t, Trade(&a, &b, 1, 2), ErrTradeConscious, "a's only conscious monster for a fainted one")
	assert.ErrorIs(t, Trade(&a, &b, 1, 9), ErrTradeMonster, "b has no monster 9")
	assert.ErrorIs(t, Trade(&a, &b, 0, 1), ErrTradeMonster)
	a.Battle = &Battle{}
	assert.ErrorIs(t, Trade(&a, &b, 1, 1), ErrTradeBattle)
	a.Battle = nil
	assert.Equal(t, before, a, "a failed trade changes nothing")
	assert.Equal(t, other, b)

	require.NoError(t, CheckTrade(a, b, 1, 0), "an offer alone only needs to be owned")
	require.NoError(t, Trade(&a, &b, 1, 1), "conscious for conscious")
}
