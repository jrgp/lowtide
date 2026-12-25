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

func TestTonicOnABenchedMonsterLeavesTheActiveMonsterOnScreen(t *testing.T) {
	old := battleView()
	bench := game.Monster{ID: 2, Species: 1, Level: 4, HP: 3}
	old.Party = append(old.Party, bench)
	next := old.Clone()
	next.Party[1].HP = 33
	next.Turn++
	res := &game.Result{Beats: []game.BattleBeat{{Kind: game.BeatHeal, Monster: next.Party[1], Text: "Used a Tonic on Skim."}}}
	var v presentation
	require.True(t, v.plan(old, &next, res))
	s, ok := v.current()
	require.True(t, ok)
	require.Equal(t, game.BeatHeal, s.beat.Kind)
	v.start, v.duration = time.Now(), s.duration
	assert.Equal(t, old.Party[0], v.posed(v.start.Add(v.duration))[0], "the benched monster's HP isn't shown on the active card")
	v.finish()
	assert.Equal(t, old.Party[0], v.monsters[0])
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
	v = presentation{}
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
		assert.Equal(t, "You threw a Snare. Result!", capture.message(.8), "the outcome joins the throw and stays up until Continue")
		assert.NotEmpty(t, capture.soundAt(.8, v.monsters))
	}
}

func TestOpponentCaughtFollowsCollectionAndSuccessfulCaptures(t *testing.T) {
	old := battleView()
	foe := old.Battle.Foes[0].Species
	var v presentation
	v.show(old)
	now := time.Now()
	assert.False(t, v.caught(foe, now), "a species never caught has no check")

	// The collection counts, whether or not the rider still has one.
	collected := old.Clone()
	collected.Caught |= 1 << foe
	require.Empty(t, collected.Storage)
	v.show(&collected)
	assert.True(t, v.caught(foe, now))
	assert.False(t, v.caught(foe+1, now))

	for _, outcome := range []int{-1, 1} {
		next := old.Clone()
		res := &game.Result{Beats: []game.BattleBeat{{Kind: game.BeatCapture, Side: 1, Text: "You threw a Snare.", Value: outcome}}}
		if outcome > 0 {
			next.Battle = nil
			next.Caught |= 1 << foe
			res.Text, res.Sound = "Caught Pogo!", "capture"
		}
		v = presentation{}
		require.True(t, v.plan(old, &next, res))
		v.start, v.duration = now, v.steps[0].duration
		assert.False(t, v.caught(foe, now), "the check waits for the snare to settle")
		settled := now.Add(time.Duration(float64(v.duration) * snareSettles))
		assert.Equal(t, outcome > 0, v.caught(foe, settled), "outcome %d once the snare settles", outcome)
		v.finish()
		assert.Equal(t, outcome > 0, v.caught(foe, now), "outcome %d after the catch is read", outcome)
		if outcome > 0 {
			require.Same(t, old, v.shown, "the battle stays up until the fade")
		}
	}
}

func TestOnlyBattleMessagesWaitForContinue(t *testing.T) {
	old := battleView()
	town := old.Clone()
	town.Battle = nil
	var v presentation
	require.True(t, v.plan(&town, old, &game.Result{Sound: "encounter"}))
	for _, s := range v.steps {
		assert.False(t, s.reads(), "the encounter and its opening line don't wait; the battle menu keeps the line")
	}
	assert.False(t, v.pending())

	next := old.Clone()
	next.Pos, next.Battle = game.Start, nil
	v = presentation{}
	require.True(t, v.plan(old, &next, &game.Result{Outcome: game.OutcomeDefeat, Text: "You woke up in the clinic.",
		Beats: []game.BattleBeat{{Kind: game.BeatStrike, Text: "Pogo used Bump."}, {Kind: game.BeatFaint, Text: "Smog fainted."}}}))
	var reads []phase
	for _, s := range v.steps {
		if s.reads() {
			reads = append(reads, s.kind)
		}
	}
	assert.Equal(t, []phase{battleBeat, battleBeat, dialogue, recovery}, reads, "each beat, the defeat and the recovery stay up; the fades don't")
	assert.True(t, v.pending())
}

func TestContinueIgnoresTheInputThatCameBefore(t *testing.T) {
	now := time.Now()
	var v presentation
	v.arm(now, true) // the key or touch that chose the attack is still down
	v.release(true)
	assert.False(t, v.armed(now.Add(time.Second)), "a held key doesn't read the first message")
	v.release(false)
	assert.False(t, v.armed(now.Add(promptArming-time.Millisecond)), "nor does a quick second press")
	assert.True(t, v.armed(now.Add(promptArming)))

	now = now.Add(time.Second)
	assert.True(t, v.turn(now, 1, true, readArming), "one page: Continue ends the message")
	assert.False(t, v.armed(now.Add(time.Second)), "the key that read it must be let go before the next")
	v.release(false)
	assert.False(t, v.armed(now.Add(readArming-time.Millisecond)), "a double tap reads one message")
	assert.True(t, v.armed(now.Add(readArming)))
}

func TestLongMessagesReadAPageAtATime(t *testing.T) {
	pages := textPages([]string{"Victory! +$40.", "Smog earned 38 XP!", "Smog reached level 6!", "You earned the Tide Badge!", "Smog can learn Ember."}, 2)
	assert.Equal(t, []string{"Victory! +$40. Smog earned 38 XP!", "Smog reached level 6! You earned the Tide Badge!", "Smog can learn Ember."}, pages)
	assert.Equal(t, []string{""}, textPages(nil, 3), "a step without text still has a page")

	now := time.Now()
	v := presentation{steps: []step{{kind: dialogue, text: "Victory!"}}}
	v.settle(now)
	assert.False(t, v.turn(now, len(pages), false, readArming))
	assert.Equal(t, 1, v.page)
	assert.Equal(t, now, v.pageAt, "the next page types out from the press")
	assert.True(t, v.readyAt.IsZero(), "and waits again once it has")
	assert.False(t, v.turn(now, len(pages), false, readArming))
	assert.True(t, v.turn(now, len(pages), false, readArming), "the last page ends the message")
	v.finish()
	assert.Zero(t, v.page)
}

func TestAutoBattleTextLeavesTimeToRead(t *testing.T) {
	now := time.Now()
	var v presentation
	ready := v.settle(now)
	assert.Equal(t, ready, v.settle(now.Add(time.Second)), "waiting starts when the message is first fully shown")
	assert.False(t, due(ready, now.Add(time.Hour), -1), "manual waits for Continue however long it takes")
	short, long := autoWait("Pogo fainted.", false), autoWait("Victory! +$40. Smog earned 38 XP! Smog reached level 6! You earned the Tide Badge!", false)
	assert.GreaterOrEqual(t, short, time.Second)
	assert.Greater(t, long, short, "longer text stays up longer")
	assert.LessOrEqual(t, long, 4*time.Second)
	assert.Equal(t, short/2, autoWait("Pogo fainted.", true), "2x speed halves the pace")
	assert.False(t, due(ready, now.Add(short-time.Millisecond), short))
	assert.True(t, due(ready, now.Add(short), short))
}

func TestResultsQueueBehindUnreadMessages(t *testing.T) {
	old := battleView()
	old.Battle.Duel, old.Battle.Wild = true, false
	turn := old.Clone()
	turn.Battle.Foes[0].HP--
	var v presentation
	require.True(t, v.plan(old, &turn, &game.Result{Beats: []game.BattleBeat{{Kind: game.BeatStrike, Side: 1, Monster: turn.Battle.Foes[0], Text: "Smog used Bump."}}}))
	require.Len(t, v.steps, 1)

	away := turn.Clone()
	away.Battle.OpponentAway = true
	assert.False(t, v.plan(&turn, &away, nil), "the opponent dropping out adds nothing")
	assert.Len(t, v.steps, 1, "and doesn't cut short the message being read")

	over := away.Clone()
	over.Battle = nil
	require.True(t, v.plan(&away, &over, &game.Result{Text: "Your opponent forfeited.", Sound: "victory"}))
	assert.Equal(t, "Smog used Bump.", v.steps[0].message(1), "the unread message stays first")
	assert.Equal(t, "Your opponent forfeited.", v.steps[1].text)
	assert.Equal(t, old.Battle.Title, v.shown.Battle.Title, "the battle stays on screen until its messages are read")
}

// manual lists the messages of the planned steps that wait for Continue (M) or read on by
// themselves (A), given the auto battle-text setting.
func manual(v presentation, auto bool) []string {
	var out []string
	for _, s := range v.steps {
		if s.reads() {
			text := s.message(1)
			if s.wait(text, auto, false) < 0 {
				out = append(out, "M "+text)
			} else {
				out = append(out, "A "+text)
			}
		}
	}
	return out
}

func TestRoutineMessagesReadOnAndOutcomesWait(t *testing.T) {
	old := battleView()
	foe := old.Battle.Foes[0]
	foe.HP = 0
	won := old.Clone()
	won.Battle = nil
	won.Party[0].Earn(38)
	var v presentation
	require.True(t, v.plan(old, &won, &game.Result{Sound: "level", Text: "Victory! +$17. Smog gained 38 XP and reached level 6!", Beats: []game.BattleBeat{
		{Kind: game.BeatStrike, Side: 1, Monster: foe, Text: "Smog used Bump.", Detail: "Super effective!"},
		{Kind: game.BeatFaint, Side: 1, Text: "Pogo fainted."},
		{Kind: game.BeatXP, Monster: won.Party[0], Value: 38, Text: "Smog earned 38 XP!", Detail: "Smog reached level 6!"},
	}}))
	assert.Equal(t, []string{"A Smog used Bump. Super effective!", "A Pogo fainted.", "A Smog earned 38 XP! Smog reached level 6!",
		"M Victory! +$17. Smog gained 38 XP and reached level 6!"}, manual(v, false),
		"the attack, faint and XP animation read on; the victory sums them up and waits")
	for _, m := range manual(v, true) {
		assert.Equal(t, "A", m[:1], "the auto setting reads on from everything: %s", m)
	}

	// A trainer's next monster follows a knockout: its XP and level-up wait, the send-out doesn't.
	trainer := battleView()
	trainer.Battle.Wild = false
	trainer.Battle.Foes = append(trainer.Battle.Foes, trainer.Battle.Foes[0])
	next := trainer.Clone()
	next.Battle.Enemy = 1
	v = presentation{}
	require.True(t, v.plan(trainer, &next, &game.Result{Beats: []game.BattleBeat{
		{Kind: game.BeatFaint, Side: 1, Text: "Pogo fainted."},
		{Kind: game.BeatXP, Monster: next.Party[0], Value: 20, Text: "Smog earned 20 XP!"},
		{Kind: game.BeatSend, Side: 1, Monster: next.Battle.Foes[1], Text: "Ace sent out Pogo."},
	}}))
	assert.Equal(t, []string{"A Pogo fainted.", "M Smog earned 20 XP!", "A Ace sent out Pogo."}, manual(v, false))

	// Catches wait whether the snare holds or not; the foe's reply to a miss doesn't.
	missed := old.Clone()
	v = presentation{}
	require.True(t, v.plan(old, &missed, &game.Result{Beats: []game.BattleBeat{
		{Kind: game.BeatCapture, Side: 1, Text: "You threw a Snare.", Detail: "The monster broke free!", Value: -1},
		{Kind: game.BeatStrike, Side: 0, Monster: missed.Party[0], Text: "Pogo used Bump.", Detail: "It missed!"},
	}}))
	assert.Equal(t, []string{"M You threw a Snare. The monster broke free!", "A Pogo used Bump. It missed!"}, manual(v, false))
	caught := old.Clone()
	caught.Battle = nil
	v = presentation{}
	require.True(t, v.plan(old, &caught, &game.Result{Sound: "capture", Text: "Caught Pogo!", Beats: []game.BattleBeat{
		{Kind: game.BeatCapture, Side: 1, Text: "You threw a Snare.", Detail: "Caught Pogo!", Value: 1},
	}}))
	assert.Equal(t, []string{"M You threw a Snare. Caught Pogo!"}, manual(v, false))

	// Getting away goes straight back to the map.
	v = presentation{}
	require.True(t, v.plan(old, &caught, &game.Result{Outcome: game.OutcomeEscape, Text: "Got away safely!", Sound: "select"}))
	assert.Equal(t, []string{"A Got away safely!"}, manual(v, false))
	assert.Equal(t, []phase{dialogue, fadeOut, fadeIn}, []phase{v.steps[0].kind, v.steps[1].kind, v.steps[2].kind})

	// A defeat: the fainting reads on, the recovery waits.
	v = presentation{}
	lost := old.Clone()
	lost.Battle = nil
	require.True(t, v.plan(old, &lost, &game.Result{Outcome: game.OutcomeDefeat, Text: "You woke up in the clinic.",
		Beats: []game.BattleBeat{{Kind: game.BeatFaint, Text: "Smog fainted."}}}))
	assert.Equal(t, []string{"A Smog fainted.", "A Your party fainted!", "M You woke up in the clinic."}, manual(v, false))

	// A trainer's challenge line opens the battle and reads on.
	town := old.Clone()
	town.Battle = nil
	v = presentation{}
	require.True(t, v.plan(&town, trainer, &game.Result{Speaker: "Ace", Text: "Let's battle!", Sound: "encounter"}))
	assert.Equal(t, []string{"A Let's battle!"}, manual(v, false))
}
