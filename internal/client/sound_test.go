package client

import (
	"path/filepath"
	"slices"
	"strings"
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
		out = append(out, s.soundAt(1, v.monsters)...)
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

func move(t *testing.T, name string) int {
	i := slices.IndexFunc(game.Moves[:], func(m game.Move) bool { return m.Name == name })
	require.GreaterOrEqual(t, i, 0, name)
	return i + 1
}

// A strike opens with its move's sound, then layers how well it landed, a critical hit and
// what it left behind, at most two layers.
func TestStrikeCuesLayerMoveAndEffectiveness(t *testing.T) {
	grass := slices.IndexFunc(game.Dex, func(s game.Species) bool { return s.Type == game.Grass })
	require.GreaterOrEqual(t, grass, 0)
	old := battleView()
	old.Battle.Foes[0] = game.Monster{Species: grass, Level: 5}
	old.Battle.Foes[0].Heal()
	hit := old.Battle.Foes[0]
	hit.HP -= 3
	burned := hit
	burned.Combat.Condition = game.Burn
	asleep := old.Battle.Foes[0]
	asleep.Combat.Condition = game.Sleep
	fire, water, normal := int(game.Fire)+1, int(game.Water)+1, int(game.Normal)+1
	for _, c := range []struct {
		name string
		beat game.BattleBeat
		want []string
	}{
		{"super effective", game.BattleBeat{Move: move(t, "Sparks"), Element: fire, Monster: hit}, []string{"fire-light", "super"}},
		{"heavy and resisted", game.BattleBeat{Move: move(t, "Torrent"), Element: water, Monster: hit}, []string{"water-heavy", "weak"}},
		{"neutral", game.BattleBeat{Move: move(t, "Slam"), Element: normal, Monster: hit}, []string{"strike-heavy"}},
		{"override", game.BattleBeat{Move: move(t, "Scratch"), Element: normal, Monster: hit}, []string{"slash"}},
		{"critical", game.BattleBeat{Move: move(t, "Kiln"), Element: fire, Crit: true, Monster: hit}, []string{"fire", "super", "crit"}},
		{"burned", game.BattleBeat{Move: move(t, "Singe"), Element: fire, Monster: burned}, []string{"fire-light", "super", "burn"}},
		{"at most two layers", game.BattleBeat{Move: move(t, "Singe"), Element: fire, Crit: true, Monster: burned}, []string{"fire-light", "super", "crit"}},
		{"priority", game.BattleBeat{Move: move(t, "Quickstep"), Element: normal, Monster: hit}, []string{"strike-light", "quick"}},
		{"miss", game.BattleBeat{Move: move(t, "Sparks"), Miss: true, Monster: old.Battle.Foes[0]}, []string{"fire-light", "miss"}},
		{"technique", game.BattleBeat{Move: move(t, "Stoke"), Monster: old.Battle.Foes[0]}, []string{"buff"}},
		{"put to sleep", game.BattleBeat{Move: move(t, "Drowse"), Monster: asleep}, []string{"sleep"}},
		{"poisoned by a technique", game.BattleBeat{Move: move(t, "Oil Slick"), Monster: func() game.Monster {
			m := old.Battle.Foes[0]
			m.Combat.Condition = game.PoisonStatus
			return m
		}()}, []string{"poison-light", "toxic"}},
		{"recoil", game.BattleBeat{Move: move(t, "Avalanche"), Element: int(game.Ice) + 1, Monster: hit}, []string{"ice-heavy", "super", "recoil"}},
		{"drain", game.BattleBeat{Move: move(t, "Siphon Spark"), Element: int(game.Electric) + 1, Monster: hit}, []string{"zap", "weak", "drain"}},
		{"poison priority", game.BattleBeat{Move: move(t, "Quick Sting"), Element: int(game.Poison) + 1, Monster: hit}, []string{"poison-light", "super", "quick"}},
		{"heal", game.BattleBeat{Move: move(t, "Hibernate"), Monster: old.Battle.Foes[0]}, []string{"cure"}},
		{"asleep", game.BattleBeat{Asleep: true, Monster: old.Battle.Foes[0]}, []string{"sleep"}},
		{"struggle", game.BattleBeat{Element: normal, Monster: hit}, []string{"strike"}},
	} {
		next := old.Clone()
		c.beat.Kind, c.beat.Side, c.beat.Text = game.BeatStrike, 1, "Smog used a move."
		next.Battle.Foes[0] = c.beat.Monster
		var v presentation
		require.True(t, v.plan(old, &next, &game.Result{Beats: []game.BattleBeat{c.beat}}), c.name)
		assert.Equal(t, c.want, played(v), c.name)
	}
}

// Every move sounds, through its own entry or the fallback by element, power and effect,
// and every cue is a file the build makes.
func TestEveryMoveHasASound(t *testing.T) {
	cues := allCues()
	assert.Len(t, cues, len(slices.Compact(slices.Sorted(slices.Values(cues)))), "no cue is listed twice")
	for _, mv := range game.Moves {
		assert.Contains(t, cues, moveSound(mv), mv.Name)
	}
	for name, cue := range moveOverrides {
		assert.True(t, slices.ContainsFunc(game.Moves[:], func(m game.Move) bool { return m.Name == name }), "override for unknown move %q", name)
		assert.Contains(t, cues, cue, name)
	}
	assert.Equal(t, "ice-heavy", moveSound(game.Move{Name: "New", Type: game.Ice, Power: 90}), "a new move falls back to its element")
	assert.Equal(t, "guard", moveSound(game.Move{Name: "New", Type: game.Fire, Effect: game.Guard}), "a new technique falls back to its effect")
	assert.Equal(t, "strike", moveSound(game.Move{Name: "New", Type: game.Element(99), Power: 50}), "an unknown element sounds like a strike")

	built, err := filepath.Glob("../web/dist/assets/*.mp3")
	require.NoError(t, err)
	require.NotEmpty(t, built, "build the assets first (make)")
	var names []string
	for _, f := range built {
		names = append(names, strings.TrimSuffix(filepath.Base(f), ".mp3"))
	}
	assert.ElementsMatch(t, cues, names, "the client plays exactly the cues tools/assetgen/sounds.py builds")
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
	assert.Equal(t, []string{"strike", "faint", "xp", "level", "victory"}, played(v))
	v = presentation{}
	require.True(t, v.plan(old, &won, &game.Result{Sound: "badge", Text: "Victory! You earned the badge!", Beats: beats}))
	assert.Equal(t, []string{"strike", "faint", "xp", "level", "badge"}, played(v))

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
	require.True(t, v.plan(old, &lost, &game.Result{Outcome: game.OutcomeDefeat, Text: "You woke up in the clinic.",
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
