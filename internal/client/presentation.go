package client

import (
	"fmt"
	"time"

	"lowtide/internal/game"
)

type phase uint8

const (
	dialogue phase = iota
	encounter
	fadeOut
	fadeIn
	recovery
	battleBeat
)

type step struct {
	kind      phase
	duration  time.Duration
	text, cue string
	// speaker heads a dialogue step said by an NPC, such as a trainer's challenge.
	speaker string
	beat    game.BattleBeat
	show    *game.Player
	enter   bool
}

type presentation struct {
	shown    *game.Player
	monsters [2]game.Monster
	steps    []step
	start    time.Time
	duration time.Duration
	damaged  bool
}

func (v *presentation) show(p *game.Player) {
	v.shown = p
	if p != nil && p.Battle != nil {
		b := p.Battle
		v.monsters = [2]game.Monster{p.Party[b.Active], b.Foes[b.Enemy]}
	}
}

func (v *presentation) reset(p *game.Player) {
	v.steps = v.steps[:0]
	v.start = time.Time{}
	v.show(p)
}

func (v *presentation) current() (step, bool) {
	if len(v.steps) == 0 {
		return step{}, false
	}
	return v.steps[0], true
}

func (v *presentation) progress(now time.Time) float64 {
	if v.start.IsZero() {
		return 0
	}
	return min(1, max(0, float64(now.Sub(v.start))/float64(v.duration)))
}

func (v *presentation) apply(s step) {
	if s.show != nil {
		v.show(s.show)
	}
	if s.kind == battleBeat && s.beat.Kind == game.BeatSend {
		v.monsters[s.beat.Side] = s.beat.Monster
	}
}

func (v *presentation) finish() {
	s := v.steps[0]
	if s.kind == battleBeat {
		switch s.beat.Kind {
		case game.BeatXP:
			// Benched monsters that shared the XP aren't on screen; only their message shows.
			if s.beat.Monster.ID == v.monsters[0].ID {
				v.monsters[0] = s.beat.Monster
			}
		case game.BeatStrike, game.BeatHeal:
			v.monsters[s.beat.Side] = s.beat.Monster
			if s.beat.SelfHP != 0 {
				v.monsters[1-s.beat.Side].HP = s.beat.SelfHP
			}
		case game.BeatCapture:
			if s.beat.Value > 0 {
				v.monsters[1].HP = 0
			}
		}
	}
	v.steps = v.steps[1:]
	v.start = time.Time{}
}

// Each server result replaces the bounded sequence rather than accumulating
// stale animations behind a newer state (e.g. a duel disconnect).
func (v *presentation) plan(old, next *game.Player, res *game.Result) bool {
	v.reset(old)
	if old == nil || len(old.Party) == 0 {
		v.show(next)
		return false
	}
	add := func(kind phase, ms int, text, cue string) {
		v.steps = append(v.steps, step{kind: kind, duration: time.Duration(ms) * time.Millisecond, text: text, cue: cue})
	}
	switch {
	case old.Battle == nil && next.Battle != nil && res != nil:
		b := next.Battle
		if !b.Wild && res.Text != "" {
			add(dialogue, 520, res.Text, "")
			v.steps[len(v.steps)-1].speaker = res.Speaker
		}
		add(encounter, 250, "", "encounter")
		foe := game.Dex[b.Foes[b.Enemy].Species].Name
		message := "Wild " + foe + " appeared!"
		if !b.Wild {
			message = b.Title + " sent out " + foe + "!"
			if b.Duel {
				message = "Friendly duel! Opponent sent out " + foe + "."
			}
		}
		add(fadeIn, 670, message, "")
		v.steps[len(v.steps)-1].show = next
		v.steps[len(v.steps)-1].enter = true
	case old.Battle != nil && res != nil:
		for _, b := range res.Beats[:min(12, len(res.Beats))] {
			ms, cue := 350, ""
			switch b.Kind {
			case game.BeatStrike:
				ms, cue = 495, "attack"
			case game.BeatFaint:
				ms, cue = 460, "faint"
			case game.BeatSend, game.BeatHeal:
				ms, cue = 350, "select"
			case game.BeatCapture:
				ms, cue = 980, "throw"
			case game.BeatXP:
				ms, cue = 640, "xp"
			}
			v.steps = append(v.steps, step{kind: battleBeat, duration: time.Duration(ms) * time.Millisecond, beat: b, cue: cue})
		}
		if next.Battle == nil {
			defeat := res.Outcome == game.OutcomeDefeat
			if defeat {
				add(dialogue, 540, "Your party fainted!", "defeat")
			} else if res.Sound != "capture" {
				cue := res.Sound
				if cue == "level" {
					cue = "victory"
				}
				add(dialogue, 650, res.Text, cue)
			}
			add(fadeOut, 210, "", "")
			if defeat {
				add(recovery, 850, res.Text, "")
			}
			add(fadeIn, 250, "", "")
			v.steps[len(v.steps)-1].show = next
		}
	case old.Pos.Map != next.Pos.Map || res != nil && res.Travel:
		cue := ""
		if res != nil {
			cue = res.Sound
		}
		add(fadeOut, 180, "", cue)
		add(fadeIn, 235, "", "")
		v.steps[len(v.steps)-1].show = next
	}
	if len(v.steps) == 0 {
		v.show(next)
	}
	return len(v.steps) != 0
}

func (v *presentation) posed(now time.Time) [2]game.Monster {
	m := v.monsters
	if s, ok := v.current(); ok && s.kind == battleBeat {
		b, k := s.beat, v.progress(now)
		side := b.Side
		switch b.Kind {
		case game.BeatStrike:
			k = min(1, max(0, (k-.33)/.42))
			m[side].HP += int(float64(b.Monster.HP-m[side].HP) * k)
			if b.SelfHP != 0 {
				m[1-side].HP += int(float64(b.SelfHP-m[1-side].HP) * k)
			}
		case game.BeatHeal:
			m[side].HP += int(float64(b.Monster.HP-m[side].HP) * k)
		case game.BeatXP:
			if b.Monster.ID == m[0].ID {
				m[0].Earn(int(float64(b.Value) * min(1, k/.8)))
			}
		}
	}
	return m
}

func (s step) message(k float64) string {
	if s.kind != battleBeat {
		return s.text
	}
	b := s.beat
	switch b.Kind {
	case game.BeatStrike:
		if k > .66 && b.Detail != "" {
			return b.Detail
		}
	case game.BeatCapture:
		if k > .67 {
			return b.Detail
		}
	case game.BeatXP:
		if k > .65 && b.Detail != "" {
			return b.Detail
		}
	}
	return b.Text
}

func (s step) soundAt(k float64, old [2]game.Monster) string {
	if s.kind != battleBeat {
		return ""
	}
	switch s.beat.Kind {
	case game.BeatStrike:
		if k >= .34 && old[s.beat.Side].HP > s.beat.Monster.HP {
			return "damage"
		}
	case game.BeatCapture:
		if k >= .67 {
			if s.beat.Value > 0 {
				return "capture"
			}
			return "break"
		}
	case game.BeatXP:
		if k >= .65 && s.beat.Detail != "" {
			return "level"
		}
	}
	return ""
}

func battleScene(p *game.Player) string {
	backdrop := 0
	if p.Pos.Map >= 0 && p.Pos.Map < len(game.World) {
		backdrop = game.World[p.Pos.Map].Backdrop
	}
	return fmt.Sprintf("scene-%d.png", backdrop)
}
