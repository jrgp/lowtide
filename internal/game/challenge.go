package game

import "math"

// BattleOffer is what an NPC trainer says when talked to: who they are and how big and
// strong their team is, never which monsters or moves. Talking never starts the battle;
// the rider accepts with ActBattle and Arg, which the server validates again. Reason,
// when set, says why the battle is unavailable, and the team is then left out.
type BattleOffer struct {
	Map, NPC                     int
	Name, Role, Greeting         string
	Monsters, MinLevel, MaxLevel int    `msgpack:",omitempty"`
	Rematch                      bool   `msgpack:",omitempty"`
	Reason                       string `msgpack:",omitempty"`
}

// Arg identifies the trainer in an ActBattle intent: the map in the high bits and the
// NPC's index on it in the low eight.
func (o BattleOffer) Arg() int { return o.Map<<8 | o.NPC }

// TrainerRole is how trainer n on map m is introduced, such as "Grass Gym Leader".
func TrainerRole(m, n int) string {
	if t := Trainers[m][n]; t.Badge > 0 {
		return BadgeNames[t.Badge-1] + " Gym Leader"
	}
	for _, t := range Trainers[m] {
		if t.Badge > 0 {
			return BadgeNames[t.Badge-1] + " Gym Trainer"
		}
	}
	return "Trainer"
}

// offer is the battle trainer n on the rider's map offers, and the team they would use.
func (p *Player) offer(n int) (BattleOffer, Trainer) {
	m := p.Pos.Map
	t := Trainers[m][n]
	o := BattleOffer{Map: m, NPC: n, Name: World[m].NPCs[n].Name, Role: TrainerRole(m, n)}
	switch {
	case t.Badge > 0 && p.Badges[t.Badge-1]:
		if !p.allBadges() {
			o.Reason = "Rematches unlock after completing the gym campaign. " + p.GymRecords[t.Badge-1].summary()
			return o, Trainer{}
		}
		rematch, ok := GymRematches[m]
		if !ok || rematch.Badge != t.Badge {
			o.Reason = "This gym has no rematch team."
			return o, Trainer{}
		}
		o.Rematch, t = true, rematch.Rematch(p.ID, p.TrainerWins[rematch.ID])
	case t.Badge == 0 && p.TrainerWins[t.ID] > 0:
		o.Rematch, t = true, t.Rematch(p.ID, p.TrainerWins[t.ID])
	case Openers[m][n]:
		t.Team = []int{p.easiest(t.Team)}
	}
	o.Greeting, o.Monsters, o.MinLevel, o.MaxLevel = t.Greeting, len(t.Team), t.level(0), t.level(len(t.Team)-1)
	return o, t
}

// acceptBattle starts the battle the rider accepted with ActBattle, checking again that they
// stand beside that trainer and that the battle is still available.
func (p *Player) acceptBattle(here Map, arg, turn int) (Result, error) {
	m, n := arg>>8, arg&0xff
	if m != p.Pos.Map || n >= len(here.NPCs) || here.NPCs[n].Role != "trainer" ||
		abs(here.NPCs[n].X-p.Pos.X)+abs(here.NPCs[n].Y-p.Pos.Y) != 1 {
		return reject("Move next to that trainer to battle.")
	}
	if turn != p.Turn {
		return reject("That challenge is no longer available.")
	}
	npc := here.NPCs[n]
	o, t := p.offer(n)
	if o.Reason != "" {
		return Result{}, Speech{npc.Name, o.Reason}
	}
	p.startBattle(npc.Name, false, n, t)
	text := npc.Text
	if o.Rematch {
		p.Battle.Rematch = true
		for i, species := range t.Team {
			p.Battle.Foes[i] = NewRematchMonster(species, t.level(i))
		}
		if t.Badge > 0 {
			text += " " + p.GymRecords[t.Badge-1].summary()
		}
	}
	return Result{Speaker: npc.Name, Text: text, Sound: "encounter"}, nil
}

// easiest is the species in team that the rider's lead, the first monster able to battle,
// has the clearest type advantage over: the most damage dealt over damage taken, by
// Effect. Ties go to the earlier species.
func (p *Player) easiest(team []int) int {
	lead := Dex[p.Party[max(0, p.firstHealthy(-1))].Species].Type
	best, edge := team[0], math.MinInt
	for _, id := range team {
		foe := Dex[id].Type
		if e := Effect[lead][foe] - Effect[foe][lead]; e > edge {
			best, edge = id, e
		}
	}
	return best
}

func abs(n int) int { return max(n, -n) }
