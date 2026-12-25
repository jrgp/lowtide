package client

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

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
	// outcome marks a message worth stopping for, such as a catch, XP, a level-up or a
	// battle's result: it waits for Continue, where routine messages read on by themselves.
	outcome bool
}

type presentation struct {
	shown    *game.Player
	monsters [2]game.Monster
	steps    []step
	// captured is whether a capture shown since the last state has succeeded.
	captured bool
	start    time.Time
	duration time.Duration
	damaged  bool
	// A message that reads waits for Continue once it is fully shown: page is the page of
	// it on screen, typed from pageAt, and readyAt is when it began waiting. The guard keeps
	// the press that chose the battle action, a held key or a double tap from reading on.
	page            int
	pageAt, readyAt time.Time
	guard
	// read counts the pages read since the game started, for the ?fx debug report.
	read int
}

// readArming is how long Continue ignores input after it reads a message.
const readArming = 150 * time.Millisecond

// rushWait is how long a message stays once shown while a duel turn is about to time out.
const rushWait = 300 * time.Millisecond

// reads is whether the step is a battle message that stays up to be read, by itself for a
// routine message or until Continue for an outcome. The battle's opening "Wild Pogo
// appeared!" doesn't: the battle menu goes on showing it.
func (s step) reads() bool {
	switch s.kind {
	case battleBeat, recovery:
		return true
	case dialogue:
		return s.text != ""
	}
	return false
}

// arm makes Continue ignore input until promptArming has passed and, if held, until the
// keys and pointers that could press it are released: it starts a new presentation.
func (v *presentation) arm(now time.Time, held bool) {
	v.guard = guard{armsAt: now.Add(promptArming), held: held}
}

// settle records that the current message is fully shown and returns when it was first.
func (v *presentation) settle(now time.Time) time.Time {
	if v.readyAt.IsZero() {
		v.readyAt = now
	}
	return v.readyAt
}

// turn reads on from the waiting message: to its next page of pages, or reports that the
// step is done. held is whether an input that could read on is down, and arming is how long
// Continue then ignores input.
func (v *presentation) turn(now time.Time, pages int, held bool, arming time.Duration) (done bool) {
	v.guard = guard{armsAt: now.Add(arming), held: held}
	v.readyAt = time.Time{}
	v.read++
	if v.page+1 < pages {
		v.page++
		v.pageAt = now
		return false
	}
	return true
}

// due is whether a message shown since readyAt reads on by itself after wait. A negative
// wait is manual: it waits for Continue.
func due(readyAt, now time.Time, wait time.Duration) bool {
	return wait >= 0 && !readyAt.IsZero() && !now.Before(readyAt.Add(wait))
}

// wait is how long a fully shown page of s's text stays before reading on by itself, or -1
// for an outcome that waits for Continue. Routine messages, and every message with the auto
// battle-text setting, stay long enough to read (autoWait).
func (s step) wait(text string, auto, fast bool) time.Duration {
	if s.outcome && !auto {
		return -1
	}
	return autoWait(text, fast)
}

// autoWait is how long a page of text that reads on by itself stays once it is shown: long
// enough to read it, and half that at 2x speed.
func autoWait(text string, fast bool) time.Duration {
	wait := min(4*time.Second, 900*time.Millisecond+35*time.Millisecond*time.Duration(utf8.RuneCountInString(text)))
	if fast {
		wait /= 2
	}
	return wait
}

// textPages splits wrapped lines into pages of size lines, as the dialogue box shows them.
// There is always at least one page, if only an empty one.
func textPages(lines []string, size int) []string {
	pages := []string{}
	for from := 0; from < len(lines); from += size {
		pages = append(pages, strings.Join(lines[from:min(len(lines), from+size)], " "))
	}
	if len(pages) == 0 {
		pages = append(pages, "")
	}
	return pages
}

// pending is whether a message that reads is still to be shown or read.
func (v *presentation) pending() bool {
	for _, s := range v.steps {
		if s.reads() {
			return true
		}
	}
	return false
}

func (v *presentation) show(p *game.Player) {
	v.shown = p
	v.captured = false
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

// snareSettles is how far through a capture the snare stops shaking: a monster that broke
// free reappears and a caught one stays in the snare.
const snareSettles = .67

// caught is whether the opponent's card checks off species: the rider's collection has
// it, or a capture shown now succeeded once its snare settled, before the state that
// records the catch is shown.
func (v *presentation) caught(species int, now time.Time) bool {
	if v.captured || v.shown != nil && v.shown.CaughtSpecies(species) {
		return true
	}
	s, ok := v.current()
	return ok && s.kind == battleBeat && s.beat.Kind == game.BeatCapture && s.beat.Value > 0 && v.progress(now) >= snareSettles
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
		case game.BeatHeal:
			// A tonic can heal a benched monster, which isn't on screen.
			if s.beat.Monster.ID == v.monsters[s.beat.Side].ID {
				v.monsters[s.beat.Side] = s.beat.Monster
			}
		case game.BeatStrike:
			v.monsters[s.beat.Side] = s.beat.Monster
			if s.beat.SelfHP != 0 {
				v.monsters[1-s.beat.Side].HP = s.beat.SelfHP
			}
		case game.BeatCapture:
			if s.beat.Value > 0 {
				v.monsters[1].HP = 0
				v.captured = true
			}
		}
	}
	v.steps = v.steps[1:]
	v.start, v.readyAt, v.page = time.Time{}, time.Time{}, 0
}

// plan queues the presentation of the change from old to next and reports whether it
// added steps. Steps still to be shown or read stay ahead of the new ones, so a result
// that arrives while the rider reads, such as a duel opponent's forfeit, waits its turn
// and a state without news, such as an opponent dropping out, doesn't cut them short.
func (v *presentation) plan(old, next *game.Player, res *game.Result) bool {
	if len(v.steps) != 0 {
		before := len(v.steps)
		if old != nil && len(old.Party) != 0 {
			v.queue(old, next, res)
		}
		return len(v.steps) > before
	}
	v.reset(old)
	if old == nil || len(old.Party) == 0 {
		v.show(next)
		return false
	}
	v.queue(old, next, res)
	if len(v.steps) == 0 {
		v.show(next)
	}
	return len(v.steps) != 0
}

func (v *presentation) queue(old, next *game.Player, res *game.Result) {
	add := func(kind phase, ms int, text, cue string) {
		v.steps = append(v.steps, step{kind: kind, duration: time.Duration(ms) * time.Millisecond, text: text, cue: cue})
	}
	switch {
	case old.Battle == nil && next.Battle != nil && res != nil:
		b := next.Battle
		if !b.Wild && res.Text != "" {
			add(dialogue, 520, res.Text, "") // the trainer's opening line
			v.steps[len(v.steps)-1].speaker = res.Speaker
		}
		cue := "trainer"
		if b.Wild {
			cue = "encounter"
		}
		add(encounter, 250, "", cue)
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
		// A catch is an outcome. So is XP, unless the battle ends here: then the closing
		// message sums up the prize, XP and level-ups, or the duel's results screen does.
		over := next.Battle == nil
		for _, b := range res.Beats[:min(12, len(res.Beats))] {
			ms, cue := 350, ""
			switch b.Kind {
			case game.BeatStrike:
				ms, cue = 495, strikeSound(b)
			case game.BeatFaint:
				ms, cue = 460, "faint"
			case game.BeatSend:
				ms, cue = 350, "select"
			case game.BeatHeal:
				ms, cue = 350, "heal"
			case game.BeatCapture:
				ms, cue = 980, "throw"
			case game.BeatXP:
				ms, cue = 640, "xp"
			}
			v.steps = append(v.steps, step{kind: battleBeat, duration: time.Duration(ms) * time.Millisecond, beat: b, cue: cue,
				outcome: b.Kind == game.BeatCapture || b.Kind == game.BeatXP && !over})
		}
		if over {
			defeat := res.Outcome == game.OutcomeDefeat
			if defeat {
				add(dialogue, 540, "Your party fainted!", "defeat")
			} else if res.Sound != "capture" {
				// A level-up already sounded with its XP; the battle closes with the victory
				// jingle, or the badge fanfare when it won one.
				cue := res.Sound
				if cue == "level" {
					cue = "victory"
				}
				add(dialogue, 650, res.Text, cue)
				// Getting away returns to the map once it is read; a victory waits.
				v.steps[len(v.steps)-1].outcome = res.Outcome != game.OutcomeEscape
			}
			add(fadeOut, 210, "", "")
			if defeat {
				add(recovery, 850, res.Text, "")
				v.steps[len(v.steps)-1].outcome = true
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
			if b.Monster.ID == m[side].ID {
				m[side].HP += int(float64(b.Monster.HP-m[side].HP) * k)
			}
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
	// A beat's detail, such as a critical hit, a catch or a level-up, follows its text
	// once the animation reaches it, and both stay up until Continue.
	b := s.beat
	at := 2.0
	switch b.Kind {
	case game.BeatStrike:
		at = .66
	case game.BeatCapture:
		at = snareSettles
	case game.BeatXP:
		at = .65
	}
	if k <= at || b.Detail == "" {
		return b.Text
	}
	if b.Text == "" {
		return b.Detail
	}
	return b.Text + " " + b.Detail
}

// soundAt is the cues a step's animation reaches at progress k: a strike's impact layers,
// a catch or break-out, a level-up. old is the monsters on screen before the step.
func (s step) soundAt(k float64, old [2]game.Monster) []string {
	if s.kind != battleBeat {
		return nil
	}
	switch s.beat.Kind {
	case game.BeatStrike:
		if k >= .34 {
			return impactSounds(s.beat, old[s.beat.Side])
		}
	case game.BeatCapture:
		if k >= snareSettles {
			if s.beat.Value > 0 {
				return []string{"capture"}
			}
			return []string{"break"}
		}
	case game.BeatXP:
		if k >= .65 && s.beat.Detail != "" {
			return []string{"level"}
		}
	}
	return nil
}

func battleScene(p *game.Player) string {
	backdrop := 0
	if p.Pos.Map >= 0 && p.Pos.Map < len(game.World) {
		backdrop = game.World[p.Pos.Map].Backdrop
	}
	return fmt.Sprintf("scene-%d.png", backdrop)
}
