package client

import (
	"slices"

	"lowtide/internal/game"
)

// A move's sound is declared here rather than per move, so a new move sounds right without
// an entry: a damaging move sounds like its element, lighter or heavier with its power, and a
// technique (no power) like what it does. moveOverrides names the few moves that sound like
// something else. tools/assetgen/sounds.py builds every cue these name.

// elementSounds is each element's family of cues: name-light, name and name-heavy.
var elementSounds = [...]string{
	game.Fire: "fire", game.Water: "water", game.Grass: "grass", game.Normal: "strike",
	game.Electric: "zap", game.Flying: "wind", game.Ice: "ice", game.Poison: "poison",
}

// lightBelow and heavyFrom split a family by power: Warm Snap (31) is light, Backfire (65)
// heavy.
const lightBelow, heavyFrom = 40, 65

// techniqueSounds are the moves without power, by effect.
var techniqueSounds = map[game.MoveEffect]string{
	game.Heal: "cure", game.Boost: "buff", game.Guard: "guard", game.Haste: "haste", game.Focus: "focus",
	game.Sleep: "sleep", game.PoisonStatus: "poison-light", game.Burn: "burn", game.Blur: "blur",
}

var moveOverrides = map[string]string{
	"Scratch":    "slash", // claws rather than a body blow
	"Side Swipe": "slash",
	"Tailwind":   "wind-light", // a gust, though it is a Normal move
}

// moveSound is the cue a move plays as its attacker lunges.
func moveSound(mv game.Move) string {
	if cue, ok := moveOverrides[mv.Name]; ok {
		return cue
	}
	if cue, ok := techniqueSounds[mv.Effect]; ok && mv.Power == 0 {
		return cue
	}
	cue := "strike"
	if int(mv.Type) < len(elementSounds) {
		cue = elementSounds[mv.Type]
	}
	switch {
	case mv.Power < lightBelow:
		return cue + "-light"
	case mv.Power >= heavyFrom:
		return cue + "-heavy"
	}
	return cue
}

// beatMove is the move a strike beat used; Struggle and older servers send none.
func beatMove(b game.BattleBeat) (game.Move, bool) {
	if b.Move < 1 || b.Move > len(game.Moves) {
		return game.Move{}, false
	}
	return game.Moves[b.Move-1], true
}

// strikeSound is the cue a strike opens with: its move, or a yawn for a turn lost to sleep.
func strikeSound(b game.BattleBeat) string {
	if b.Asleep {
		return "sleep"
	}
	if mv, ok := beatMove(b); ok {
		return moveSound(mv)
	}
	return "strike"
}

// effectSounds are the layers for what a move leaves behind once it lands.
var effectSounds = map[game.MoveEffect]string{
	game.Boost: "buff", game.Guard: "guard", game.Haste: "haste", game.Focus: "focus",
	game.Priority: "quick", game.Recoil: "recoil", game.Drain: "drain",
}

// conditionSounds are the layers for a target newly burned, poisoned or asleep.
var conditionSounds = map[game.MoveEffect]string{game.Burn: "burn", game.PoisonStatus: "toxic", game.Sleep: "sleep"}

// impactSounds are the cues layered over a strike's move sound as it lands, at most two: a
// miss; otherwise how well a hit landed and a critical hit, then what the move left behind.
// old is the target before the strike.
func impactSounds(b game.BattleBeat, old game.Monster) []string {
	if b.Asleep {
		return nil
	}
	if b.Miss {
		return []string{"miss"}
	}
	var out []string
	if b.Element > 0 && b.Element <= len(game.Effect) {
		switch game.Effect[b.Element-1][game.Dex[b.Monster.Species].Type] {
		case 200:
			out = append(out, "super")
		case 50:
			out = append(out, "weak")
		case 0:
			return []string{"weak"} // nothing else happened
		}
	}
	if b.Crit {
		out = append(out, "crit")
	}
	mv, ok := beatMove(b)
	if !ok {
		return out
	}
	layer := ""
	switch {
	case conditionSounds[b.Monster.Combat.Condition] != "" && old.Combat.Condition != b.Monster.Combat.Condition:
		layer = conditionSounds[b.Monster.Combat.Condition]
	case mv.Effect == game.Blur && b.Monster.Combat.Aim < old.Combat.Aim:
		layer = "blur"
	case mv.Power > 0:
		layer = effectSounds[mv.Effect]
	}
	if layer != "" && layer != moveSound(mv) && len(out) < 2 {
		out = append(out, layer)
	}
	return out
}

// moveSounds are the cues of every move in moves, for fetching as a battle starts.
func moveSounds(moves []int) []string {
	var out []string
	for _, i := range moves {
		if i >= 0 && i < len(game.Moves) {
			if cue := moveSound(game.Moves[i]); !slices.Contains(out, cue) {
				out = append(out, cue)
			}
		}
	}
	return out
}
