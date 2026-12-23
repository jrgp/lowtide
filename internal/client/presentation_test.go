package client

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"lowtide/internal/game"
)

func battleView() *game.Player {
	p := game.NewPlayer()
	ally := game.Monster{ID: 1, Species: 0, Level: 5, XP: 120}
	foe := game.Monster{Species: 9, Level: 3}
	ally.Heal()
	foe.Heal()
	p.Party = []game.Monster{ally}
	p.Battle = &game.Battle{Title: "Wild Pogo", Wild: true, Foes: []game.Monster{foe}}
	return &p
}

func TestSameMapTravelFadesFromOldPositionToNew(t *testing.T) {
	old := battleView()
	old.Battle = nil
	next := old.Clone()
	next.Pos.X++
	var v presentation
	require.True(t, v.plan(old, &next, &game.Result{Travel: true}))
	require.Equal(t, fadeOut, v.steps[0].kind)
	assert.Equal(t, old.Pos, v.shown.Pos)
	v.finish()
	require.Equal(t, fadeIn, v.steps[0].kind)
	v.apply(v.steps[0])
	assert.Equal(t, next.Pos, v.shown.Pos)
}

func TestVictoryPresentationKeepsOldSceneUntilAfterRewards(t *testing.T) {
	old := battleView()
	next := old.Clone()
	foe := old.Battle.Foes[0]
	foe.HP = 0
	next.Battle = nil
	next.Party[0].Earn(38)
	res := &game.Result{Sound: "level", Text: "Victory! +$17.", Beats: []game.BattleBeat{
		{Kind: game.BeatStrike, Side: 1, Monster: foe, Text: "Smog used Bump."},
		{Kind: game.BeatFaint, Side: 1, Text: "Pogo fainted."},
		{Kind: game.BeatXP, Monster: next.Party[0], Value: 38, Text: "Smog earned 38 XP!", Detail: "Smog reached level 6!"},
	}}
	var v presentation
	require.True(t, v.plan(old, &next, res))
	v.start, v.duration = time.Now(), v.steps[0].duration
	assert.Equal(t, old.Battle.Foes[0].HP, v.posed(v.start)[1].HP)
	hp := v.posed(v.start.Add(v.duration / 2))[1].HP
	assert.Positive(t, hp)
	assert.Less(t, hp, old.Battle.Foes[0].HP)
	assert.Zero(t, v.posed(v.start.Add(v.duration))[1].HP)
	v.finish()
	require.Equal(t, game.BeatFaint, v.steps[0].beat.Kind)
	v.finish()
	v.start, v.duration = time.Now(), v.steps[0].duration
	assert.Equal(t, 5, v.posed(v.start)[0].Level)
	assert.Equal(t, next.Party[0], v.posed(v.start.Add(v.duration))[0])
	v.finish()
	require.Equal(t, "Victory! +$17.", v.steps[0].text)
	require.NotNil(t, v.shown.Battle)
	v.finish()
	require.Equal(t, fadeOut, v.steps[0].kind)
	v.finish()
	v.apply(v.steps[0])
	assert.Nil(t, v.shown.Battle)
}

func TestSharedXPForBenchedMonstersLeavesTheActiveMonsterOnScreen(t *testing.T) {
	old := battleView()
	bench := game.Monster{ID: 2, Species: 1, Level: 4}
	bench.Heal()
	old.Party = append(old.Party, bench)
	next := old.Clone()
	next.Battle = nil
	next.Party[0].Earn(19)
	next.Party[1].Earn(19)
	res := &game.Result{Sound: "victory", Text: "Victory!", Beats: []game.BattleBeat{
		{Kind: game.BeatXP, Monster: next.Party[0], Value: 19, Text: "Smog earned 19 XP!"},
		{Kind: game.BeatXP, Monster: next.Party[1], Value: 19, Text: "Skim earned 19 XP!"},
	}}
	var v presentation
	require.True(t, v.plan(old, &next, res))
	v.finish()
	s, ok := v.current()
	require.True(t, ok)
	assert.Equal(t, "Skim earned 19 XP!", s.message(1))
	v.start, v.duration = time.Now(), s.duration
	assert.Equal(t, next.Party[0], v.posed(v.start.Add(v.duration))[0], "the bench XP doesn't replace the active monster")
	v.finish()
	assert.Equal(t, next.Party[0], v.monsters[0])
}

func TestDefeatAndMapTransitionKeepOldLocationUntilReveal(t *testing.T) {
	old := battleView()
	old.Pos = game.Pos{Map: 3, X: 11, Y: 15}
	next := old.Clone()
	next.Pos, next.Battle = game.Start, nil
	res := &game.Result{Outcome: game.OutcomeDefeat, Beats: []game.BattleBeat{{Kind: game.BeatFaint}}}
	var v presentation
	require.True(t, v.plan(old, &next, res))
	for _, kind := range []phase{battleBeat, dialogue, fadeOut, recovery, fadeIn} {
		s, ok := v.current()
		require.True(t, ok)
		assert.Equal(t, kind, s.kind)
		assert.Equal(t, old.Pos, v.shown.Pos)
		v.apply(s)
		v.finish()
	}
	assert.Equal(t, game.Start, v.shown.Pos)
	assert.Empty(t, v.steps)

	nextMap := next
	nextMap.Pos.Map = 1
	require.True(t, v.plan(&next, &nextMap, nil))
	require.Equal(t, fadeOut, v.steps[0].kind)
	assert.Equal(t, game.Start, v.shown.Pos)
	v.reset(&nextMap) // Reconnect replaces even an in-progress fade.
	assert.Empty(t, v.steps)
	assert.Equal(t, nextMap.Pos, v.shown.Pos)
}

func TestTrainerIntroAndCaptureAnticipation(t *testing.T) {
	old := battleView()
	town := old.Clone()
	town.Battle = nil
	var v presentation
	require.True(t, v.plan(&town, old, &game.Result{Sound: "encounter"}))
	require.Len(t, v.steps, 2)
	assert.Equal(t, encounter, v.steps[0].kind)
	assert.Equal(t, "Wild Pogo appeared!", v.steps[1].text)
	assert.InDelta(t, time.Second.Milliseconds(), (v.steps[0].duration + v.steps[1].duration).Milliseconds(), 150)
	old.Battle.Wild, old.Battle.Title = false, "Dale"
	require.True(t, v.plan(&town, old, &game.Result{Speaker: "Dale", Text: "Up for a practice match?"}))
	require.Len(t, v.steps, 3)
	assert.Equal(t, dialogue, v.steps[0].kind)
	assert.Equal(t, "Up for a practice match?", v.steps[0].text)
	assert.Equal(t, "Dale", v.steps[0].speaker, "the challenge is headed by the trainer who issues it")
	assert.Equal(t, encounter, v.steps[1].kind)
	assert.True(t, v.steps[2].enter)
	for _, outcome := range []int{1, -1} {
		capture := step{kind: battleBeat, beat: game.BattleBeat{Kind: game.BeatCapture, Text: "You threw a Snare.", Detail: "Result!", Value: outcome}}
		assert.Equal(t, "You threw a Snare.", capture.message(.5))
		assert.Empty(t, capture.soundAt(.5, v.monsters))
		assert.Equal(t, "Result!", capture.message(.8))
		assert.NotEmpty(t, capture.soundAt(.8, v.monsters))
	}
}
