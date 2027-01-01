package game

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewPlayersStartWithOneSnare(t *testing.T) {
	assert.Equal(t, [len(Items)]int{1, 0, 3}, NewPlayer().Bag)
}

// opener is the opening trainer: the one NPC in Openers.
func opener(t *testing.T) (int, int) {
	t.Helper()
	var at [][2]int
	for m, npcs := range Openers {
		for n, ok := range npcs {
			if ok {
				at = append(at, [2]int{m, n})
			}
		}
	}
	require.Len(t, at, 1, "there is one opening trainer")
	return at[0][0], at[0][1]
}

func TestOpeningTrainerWandersBesideSpawnWithoutBlockingIt(t *testing.T) {
	m, n := opener(t)
	require.Equal(t, Start.Map, m)
	npc := World[m].NPCs[n]
	assert.Equal(t, "trainer", npc.Role)
	_, ok := Trainers[m][n]
	require.True(t, ok)
	assert.Equal(t, map[int]int{n: 2}, Beckons[m], "only the opener beckons")
	assert.Len(t, Beckons, 1)
	assert.Equal(t, "Let’s duel!", Emotes[Beckons[m][n]])

	patrol, ok := Patrols[m][n]
	require.True(t, ok, "the opener wanders like other NPCs")
	tiles, ok := routeTiles(patrol)
	require.True(t, ok)
	spawn := Pos{m, Start.X, Start.Y}
	near := false
	for _, at := range tiles {
		d := abs(at.X-spawn.X) + abs(at.Y-spawn.Y)
		assert.GreaterOrEqual(t, d, 2, "%v is never on or beside the spawn tile, so every step out stays open", at)
		near = near || d <= 4
	}
	assert.True(t, near, "the opener is within a few steps of spawn")
	assert.LessOrEqual(t, abs(npc.X-spawn.X)+abs(npc.Y-spawn.Y), 4, "and starts there")
}

// starterAt is a new rider who chose starter s, beside the opener facing it.
func starterAt(t *testing.T, s int) *Player {
	t.Helper()
	p := NewPlayer()
	_, err := p.Act(ActStarter, s, 0, time.Now())
	require.NoError(t, err)
	require.Len(t, p.Party, 1)
	require.Equal(t, 5, p.Party[0].Level, "starters begin at level 5")
	m, n := opener(t)
	npc := World[m].NPCs[n]
	p.Pos, p.Dir = Pos{m, npc.X, npc.Y + 1}, North
	return &p
}

func TestOpeningTrainerFirstBattleIsOneEasyMonster(t *testing.T) {
	m, n := opener(t)
	trainer := Trainers[m][n]
	now := time.Now()
	for s := range 3 {
		p := starterAt(t, s)
		talk, err := p.Act(ActTalk, 0, 0, now)
		require.NoError(t, err)
		require.NotNil(t, talk.Offer)
		assert.Equal(t, "Welcome to Lowtide! Want to try a friendly duel?", talk.Text)
		assert.Equal(t, BattleOffer{Map: m, NPC: n, Name: World[m].NPCs[n].Name, Role: "Trainer",
			Greeting: talk.Text, Monsters: 1, MinLevel: 3, MaxLevel: 3}, *talk.Offer)

		_, err = p.Act(ActBattle, talk.Offer.Arg(), p.Turn, now)
		require.NoError(t, err)
		require.Len(t, p.Battle.Foes, 1)
		foe, lead := p.Battle.Foes[0], Dex[s].Type
		assert.Contains(t, trainer.Team, foe.Species, "from the trainer's own roster")
		assert.Equal(t, 3, foe.Level)
		assert.Equal(t, 200, Effect[lead][Dex[foe.Species].Type], "%s hits %s hard", Dex[s].Name, Dex[foe.Species].Name)
		assert.Equal(t, 50, Effect[Dex[foe.Species].Type][lead], "%s resists %s", Dex[s].Name, Dex[foe.Species].Name)
		assert.Equal(t, 5, p.Party[0].Level, "the starter is not adjusted")
	}
}

func TestOpeningTrainerStaysFirstUntilBeatenThenRematchesNormally(t *testing.T) {
	m, n := opener(t)
	trainer := Trainers[m][n]
	now := time.Now()
	p := starterAt(t, 1)

	// A loss leaves the first battle as it was.
	accept(t, p, now)
	for i := 0; p.Battle != nil && i < 100; i++ {
		p.Party[0].HP, p.Battle.Foes[0].HP = 1, 999
		_, err := p.Act(ActAttack, 0, p.Turn, now)
		require.NoError(t, err)
	}
	require.Nil(t, p.Battle)
	assert.Empty(t, p.TrainerWins)
	npc := World[m].NPCs[n]
	p.Pos, p.Dir = Pos{m, npc.X, npc.Y + 1}, North
	accept(t, p, now)
	require.Len(t, p.Battle.Foes, 1)
	assert.Equal(t, 3, p.Battle.Foes[0].Level)

	for p.Battle != nil {
		p.Battle.Foes[p.Battle.Enemy].HP = 1
		_, err := p.Act(ActAttack, 0, p.Turn, now)
		require.NoError(t, err)
	}
	assert.Equal(t, map[int]int{trainer.ID: 1}, p.TrainerWins)

	rematch := trainer.Rematch(p.ID, 1)
	talk, err := p.Act(ActTalk, 0, 0, now)
	require.NoError(t, err)
	assert.Equal(t, BattleOffer{Map: m, NPC: n, Name: npc.Name, Role: "Trainer", Greeting: trainer.Greeting,
		Monsters: len(rematch.Team), MinLevel: rematch.Level, MaxLevel: rematch.Level + len(rematch.Team) - 1, Rematch: true}, *talk.Offer)
	_, err = p.Act(ActBattle, talk.Offer.Arg(), p.Turn, now)
	require.NoError(t, err)
	for i, foe := range p.Battle.Foes {
		assert.Equal(t, NewRematchMonster(rematch.Team[i], rematch.Level+i), foe)
	}
}

func TestBeckoningKeepsItsCadence(t *testing.T) {
	start := time.Unix(1_000, 0)
	c := NewCrowd(start)
	duel := []Beckon{{0, 4, 2}}
	assert.Equal(t, duel, c.Beckoning(start), "due at once")
	assert.Empty(t, c.Beckoning(start))
	assert.Empty(t, c.Beckoning(start.Add(BeckonEvery-time.Millisecond)))
	assert.Equal(t, duel, c.Beckoning(start.Add(BeckonEvery)))
	late := start.Add(time.Minute)
	assert.Equal(t, duel, c.Beckoning(late), "a late tick shows it once, not the missed ones")
	assert.Empty(t, c.Beckoning(late.Add(BeckonEvery-time.Millisecond)))
	assert.Equal(t, duel, c.Beckoning(late.Add(BeckonEvery)))
}
