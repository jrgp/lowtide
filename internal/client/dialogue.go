package client

import (
	"fmt"
	"time"

	"lowtide/internal/game"
)

// line is the text in the dialogue box, who says it, and the map it was said on.
type line struct {
	// speaker is an NPC's name from the game's content, "Sign", or empty for a system
	// message such as a purchase, a catch or an error.
	speaker, text string
	place         int
	// at is where the rider stood when an ordinary line was said; walking off it closes the line.
	at game.Pos
	// A line with responses is a prompt the rider must answer before doing anything else.
	// role and facts describe the speaker, such as a trainer's title and team size.
	role, facts string
	responses   []response
	focus       int
	// The guard keeps the press that opened a prompt, its key repeat or a double tap from
	// also answering it.
	guard
}

// guard ignores input until armsAt and, while held, until the keys and pointers that
// could press are all released.
type guard struct {
	armsAt time.Time
	held   bool
}

// response is one answer to a prompt. Answering sends op with arg to the server; a
// response without an op just closes the prompt.
type response struct {
	label   string
	op, arg int
	// panel, for a response without an op, is the menu panel it opens.
	panel string
}

// promptArming is how long a new prompt ignores answers.
const promptArming = 450 * time.Millisecond

// systemHeading heads lines that nobody says.
const systemHeading = "Notice"

// on is the line as seen on map m: a line ends when the rider leaves the map it was said on,
// so a speaker never follows the rider somewhere else.
func (l line) on(m int) line {
	if l.place != m {
		return line{}
	}
	return l
}

// walkedAway is whether the rider, now at pos, has stepped off the tile where l was said or
// onto another map. That ends an ordinary line, such as an NPC's talk, a sign or a notice. A
// prompt stays until it is answered: walking is blocked while it is open (client.walkable),
// so a step can never answer or decline it.
func (l line) walkedAway(pos game.Pos) bool {
	return l.text != "" && !l.prompt() && pos != l.at
}

// heading is the dialogue box's title for l: whoever says it, "Notice" for system messages,
// and otherwise idle, the place itself.
func (l line) heading(place string) string {
	switch {
	case l.text == "":
		return place
	case l.speaker != "":
		return l.speaker
	default:
		return systemHeading
	}
}

// challengeLine is the prompt for a trainer's battle offer, said on map place at now. held
// is whether an interact key or pointer is still down from the press that asked for it.
// Not Now comes first and Challenge, on the right, is focused. Arming, not the default focus,
// keeps the Interact press, key repeat or a double tap from confirming.
func challengeLine(o game.BattleOffer, place int, now time.Time, held bool) line {
	l := line{speaker: o.Name, role: o.Role, place: place, guard: guard{armsAt: now.Add(promptArming), held: held}}
	if o.Reason != "" {
		l.text = o.Reason
		l.responses = []response{{label: "OK"}}
		return l
	}
	label := "Challenge"
	if o.Rematch {
		label = "Rematch"
	}
	l.text, l.facts = o.Greeting, teamFacts(o)
	l.responses = []response{{label: "Not Now"}, {label: label, op: game.ActBattle, arg: o.Arg()}}
	l.focus = 1
	return l
}

// linkReminder suggests a guest link Discord, after the first badge, from Settings › Account.
func linkReminder(place int, now time.Time, held bool) line {
	return line{text: linkReminderText, place: place, guard: guard{armsAt: now.Add(promptArming), held: held},
		responses: []response{{label: "Not Now"}, {label: "Account", panel: "account"}}, focus: 1}
}

const linkReminderText = "First badge! Your guest progress is saved only in this browser. Link Discord in Settings › Account to keep it safe and play on any device."

// teamFacts summarizes a trainer's team without revealing it.
func teamFacts(o game.BattleOffer) string {
	monsters := "monsters"
	if o.Monsters == 1 {
		monsters = "monster"
	}
	levels := fmt.Sprintf("levels %d–%d", o.MinLevel, o.MaxLevel)
	if o.MinLevel == o.MaxLevel {
		levels = fmt.Sprintf("level %d", o.MinLevel)
	}
	return fmt.Sprintf("Team: %d %s, %s", o.Monsters, monsters, levels)
}

func (l line) prompt() bool { return len(l.responses) > 0 }

// labels are the prompt's response labels.
func (l line) labels() []string {
	out := make([]string, len(l.responses))
	for i, r := range l.responses {
		out[i] = r.label
	}
	return out
}

// cycle moves the prompt's focus by delta responses, wrapping around.
func (l *line) cycle(delta int) {
	if n := len(l.responses); n > 0 {
		l.focus = ((l.focus+delta)%n + n) % n
	}
}

// release records whether the keys and pointers that could answer are down; once all are
// up, later presses are deliberate.
func (g *guard) release(down bool) {
	if !down {
		g.held = false
	}
}

func (g guard) armed(now time.Time) bool { return !g.held && !now.Before(g.armsAt) }

// choose answers the prompt with response i, unless it isn't armed yet.
func (l line) choose(i int, now time.Time) (response, bool) {
	if i < 0 || i >= len(l.responses) || !l.armed(now) {
		return response{}, false
	}
	return l.responses[i], true
}
