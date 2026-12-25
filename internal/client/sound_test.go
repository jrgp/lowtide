package client

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"lowtide/internal/game"
)

// played is every cue a presentation sounds, in order: each step's opening cue and the one
// its animation reaches.
func played(v presentation) []string {
	var out []string
	for len(v.steps) > 0 {
		s := v.steps[0]
		v.apply(s)
		if s.cue != "" {
			out = append(out, s.cue)
		}
		if cue := s.soundAt(1, v.monsters); cue != "" {
			out = append(out, cue)
		}
		v.finish()
	}
	return out
}

func TestEncounterCuesTellWildFromTrainer(t *testing.T) {
	wild := battleView()
	town := wild.Clone()
	town.Battle = nil
	var v presentation
	require.True(t, v.plan(&town, wild, &game.Result{Sound: "encounter"}))
	assert.Equal(t, []string{"encounter"}, played(v))

	trainer := wild.Clone()
	trainer.Battle.Wild, trainer.Battle.Title = false, "Dale"
	v = presentation{}
	require.True(t, v.plan(&town, &trainer, &game.Result{Speaker: "Dale", Text: "Let's battle!", Sound: "encounter"}))
	assert.Equal(t, []string{"trainer"}, played(v))
}

func TestStrikeCuesFollowEffectiveness(t *testing.T) {
	grass := slices.IndexFunc(game.Dex, func(s game.Species) bool { return s.Type == game.Grass })
	require.GreaterOrEqual(t, grass, 0)
	old := battleView()
	old.Battle.Foes[0] = game.Monster{Species: grass, Level: 5}
	old.Battle.Foes[0].Heal()
	hit := old.Battle.Foes[0]
	hit.HP -= 3
	for _, c := range []struct {
		name string
		beat game.BattleBeat
		want []string
	}{
		{"super effective", game.BattleBeat{Element: int(game.Fire) + 1, Monster: hit}, []string{"attack", "super"}},
		{"resisted", game.BattleBeat{Element: int(game.Water) + 1, Monster: hit}, []string{"attack", "weak"}},
		{"ordinary", game.BattleBeat{Element: int(game.Normal) + 1, Monster: hit}, []string{"attack", "damage"}},
		{"miss", game.BattleBeat{Miss: true, Monster: old.Battle.Foes[0]}, []string{"attack", "miss"}},
		{"technique", game.BattleBeat{Monster: old.Battle.Foes[0]}, []string{"attack"}},
	} {
		next := old.Clone()
		c.beat.Kind, c.beat.Side, c.beat.Text = game.BeatStrike, 1, "Smog used a move."
		next.Battle.Foes[0] = c.beat.Monster
		var v presentation
		require.True(t, v.plan(old, &next, &game.Result{Sound: "damage", Beats: []game.BattleBeat{c.beat}}), c.name)
		assert.Equal(t, c.want, played(v), c.name)
	}
}

// Each outcome sounds once: a level-up with its XP and the victory jingle after, a badge's
// fanfare in place of the victory jingle, and a catch or break-out after the throw.
func TestOutcomeCuesPlayOnce(t *testing.T) {
	old := battleView()
	foe := old.Battle.Foes[0]
	foe.HP = 0
	won := old.Clone()
	won.Battle = nil
	won.Party[0].Earn(38)
	beats := []game.BattleBeat{
		{Kind: game.BeatStrike, Side: 1, Monster: foe, Element: int(game.Normal) + 1, Text: "Smog used Bump."},
		{Kind: game.BeatFaint, Side: 1, Text: "Pogo fainted."},
		{Kind: game.BeatXP, Monster: won.Party[0], Value: 38, Text: "Smog earned 38 XP!", Detail: "Smog reached level 6!"},
	}
	var v presentation
	require.True(t, v.plan(old, &won, &game.Result{Sound: "level", Text: "Victory!", Beats: beats}))
	assert.Equal(t, []string{"attack", "damage", "faint", "xp", "level", "victory"}, played(v))
	v = presentation{}
	require.True(t, v.plan(old, &won, &game.Result{Sound: "badge", Text: "Victory! You earned the badge!", Beats: beats}))
	assert.Equal(t, []string{"attack", "damage", "faint", "xp", "level", "badge"}, played(v))

	caught := old.Clone()
	caught.Battle = nil
	v = presentation{}
	require.True(t, v.plan(old, &caught, &game.Result{Sound: "capture", Text: "Caught Pogo!", Beats: []game.BattleBeat{
		{Kind: game.BeatCapture, Side: 1, Text: "You threw a Snare.", Detail: "Caught Pogo!", Value: 1},
	}}))
	assert.Equal(t, []string{"throw", "capture"}, played(v))
	free := old.Clone()
	v = presentation{}
	require.True(t, v.plan(old, &free, &game.Result{Beats: []game.BattleBeat{
		{Kind: game.BeatCapture, Side: 1, Text: "You threw a Snare.", Detail: "The monster broke free!", Value: -1},
	}}))
	assert.Equal(t, []string{"throw", "break"}, played(v))

	lost := old.Clone()
	lost.Battle = nil
	v = presentation{}
	require.True(t, v.plan(old, &lost, &game.Result{Outcome: game.OutcomeDefeat, Sound: "damage", Text: "You woke up in the clinic.",
		Beats: []game.BattleBeat{{Kind: game.BeatFaint, Text: "Smog fainted."}}}))
	assert.Equal(t, []string{"faint", "defeat"}, played(v))
}

func TestSoundPrefsMigrateAndKeepVolumeWhenMuted(t *testing.T) {
	assert.Equal(t, soundPrefs{volume: defaultVolume}, loadSoundPrefs("", ""), "new riders start at the default volume")
	assert.Equal(t, soundPrefs{volume: defaultVolume}, loadSoundPrefs("", "on"))
	assert.Equal(t, soundPrefs{volume: defaultVolume, muted: true}, loadSoundPrefs("", "off"), "a saved Off becomes a mute at the default volume")
	assert.Equal(t, soundPrefs{volume: 25, muted: true}, loadSoundPrefs("25", "off"))
	assert.Equal(t, soundPrefs{volume: defaultVolume}, loadSoundPrefs("33", "on"), "an unknown step falls back to the default")

	p := soundPrefs{volume: 50}
	muted := p.toggled()
	assert.Equal(t, soundPrefs{volume: 50, muted: true}, muted)
	assert.Zero(t, muted.gain())
	assert.Equal(t, "Muted (50%)", muted.label())
	assert.Equal(t, p, muted.toggled(), "unmuting restores the chosen volume")
	volume, sound := muted.saved()
	assert.Equal(t, muted, loadSoundPrefs(volume, sound), "saved preferences load back unchanged")

	var steps []string
	for p := (soundPrefs{volume: 75, muted: true}); len(steps) < 5; {
		p = p.stepped()
		assert.False(t, p.muted, "choosing a volume unmutes")
		steps = append(steps, p.label())
	}
	assert.Equal(t, []string{"100%", "Off", "25%", "50%", "75%"}, steps)
	off := soundPrefs{volume: 0}
	assert.True(t, off.silent())
	assert.Equal(t, soundPrefs{volume: defaultVolume}, off.toggled(), "the speaker turns Off back on at the default volume")
	assert.InDelta(t, .25, soundPrefs{volume: 25}.gain(), 1e-9)
}

func TestEvictKeepsJinglesAndBoundsVoices(t *testing.T) {
	victory := voice{"victory", true}
	assert.Empty(t, evict([]voice{victory}, "select"), "a menu tick plays over a jingle")
	assert.Equal(t, []int{0}, evict([]voice{victory}, "badge"), "a new jingle replaces the old one")
	assert.Equal(t, []int{1}, evict([]voice{victory, {"select", true}}, "select"), "the same cue restarts")
	assert.Equal(t, []int{0}, evict([]voice{{"attack", false}, victory}, "damage"), "finished voices are dropped")
	full := []voice{{"attack", true}, victory, {"damage", true}}
	assert.Equal(t, []int{0}, evict(full, "select"), "the oldest non-jingle makes room")
	assert.Equal(t, []int{1}, evict(full, "level"), "a jingle replacing a jingle needs no other room")
	for _, name := range cueNames {
		stop := evict(full, name)
		assert.LessOrEqual(t, len(full)-len(stop), maxVoices-1, name)
	}
}
