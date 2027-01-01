package game

import (
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"time"
)

const (
	PartyMax   = 6
	StorageMax = 120
	// MaxLevel is the highest level ordinary trainers' rematch teams reach. Riders'
	// monsters and gym rematch teams keep leveling past it.
	MaxLevel     = 50
	StepInterval = 150 * time.Millisecond
)

const (
	ActMove = iota + 1
	ActStarter
	// ActTalk is the Interact button: talk to an NPC, read a sign or open a nearby rider's options.
	ActTalk
	ActAttack
	ActSwitch
	ActItem
	ActFlee
	ActBuy
	ActUse
	ActDeposit
	ActWithdraw
	ActLead
	ActResync
	ActChallenge
	ActAccept
	ActDecline
	_ // wire opcode reserved for the diagnostics probe
	ActAppearance
	ActLearn
	ActOnline
	ActInteract
	ActProfile
	ActCancelInvite
	ActRecords
	ActHistory
	ActDuelDetail
	ActDirectory
	ActDirectoryProfile
	ActTravelMap
	ActTravelPlayer
	ActNickname
	ActResetNickname
	// ActBattle accepts an NPC trainer's challenge; see BattleOffer.
	ActBattle
	// Monster trades; see internal/server/trade.go.
	ActTrade
	ActTradeOffer
	ActTradeConfirm
	ActTradeCancel
	// ActEmote shows one of Emotes (arg: its index) over the rider to everyone on their map.
	ActEmote
)

// Emotes are the preset phrases a rider can show over their head; intents and messages carry
// only the index, so new ones are appended.
var Emotes = [...]string{"Hi!", "Follow me!", "Let’s duel!", "Nice!", "Good game!"}

type Monster struct {
	ID, Species, Level, XP, HP int
	PP                         [4]int
	Learned                    [4]int      `json:",omitzero" msgpack:",omitempty"`
	Pending                    uint64      `json:",omitempty" msgpack:",omitempty"`
	PendingHigh                uint64      `json:"PendingHigh,omitempty" msgpack:"PendingHigh,omitempty"`
	Combat                     combatStats `json:",omitzero" msgpack:",omitempty"`
	Origin                     Origin      `json:",omitzero" msgpack:",omitempty"`
}

// Origin is how a monster came to its rider. Monsters from before origins were recorded
// have none.
type Origin struct {
	Kind OriginKind `msgpack:",omitempty"`
	// Map is where a caught monster was caught or a starter chosen.
	Map int `json:",omitempty" msgpack:",omitempty"`
	// From is a traded monster's previous rider, named as they were at the trade.
	From string `json:",omitempty" msgpack:",omitempty"`
}

type OriginKind uint8

const (
	OriginUnknown OriginKind = iota
	OriginCaught
	OriginTraded
	OriginStarter
)

func (m Monster) MaxHP() int { return Dex[m.Species].HP + 4*m.Level }
func (m Monster) attack() int {
	n := stage(Dex[m.Species].ATK+2*m.Level, m.Combat.Attack)
	if m.Combat.Condition == Burn {
		n = n * 3 / 4
	}
	return max(1, n)
}
func (m Monster) defense() int { return stage(Dex[m.Species].DEF+2*m.Level, m.Combat.Defense) }
func (m Monster) speed() int   { return stage(Dex[m.Species].Speed+2*m.Level, m.Combat.Speed) }
func (m Monster) Moves() []int {
	var out []int
	if m.Learned[0] != 0 {
		for _, move := range m.Learned {
			if move != 0 {
				out = append(out, move-1)
			}
		}
		return out
	}
	for _, l := range Dex[m.Species].Lessons {
		if l.Level <= m.Level && len(out) < len(m.PP) {
			out = append(out, l.Move)
		}
	}
	return out
}
func (m Monster) NextXP() int { return Dex[m.Species].Curve * (2*m.Level + 4) }
func (m *Monster) Heal() {
	m.HP = m.MaxHP()
	for i, id := range m.Moves() {
		m.PP[i] = Moves[id].PP
	}
}
func createMonster(id, species, level int) Monster {
	m := Monster{ID: id, Species: species, Level: level}
	m.materializeMoves()
	m.Heal()
	return m
}
func (m *Monster) Earn(xp int) bool {
	m.materializeMoves()
	old := m.Level
	for xp > 0 {
		gain := min(xp, m.NextXP()-m.XP)
		xp -= gain
		m.XP += gain
		if m.XP == m.NextXP() {
			m.Level++
			m.XP = 0
			if m.HP > 0 {
				m.HP += 4
			}
			for _, lesson := range Dex[m.Species].Lessons {
				if lesson.Level == m.Level {
					m.addLesson(lesson.Move)
				}
			}
		}
	}
	return old != m.Level
}

type Battle struct {
	Wild                  bool
	Duel, Waiting         bool
	Rematch               bool `json:",omitempty" msgpack:",omitempty"`
	Title                 string
	Trainer, Badge, Prize int
	Active, Enemy         int
	Foes                  []Monster
	Log                   []string
	// Hitters are the IDs of party monsters that damaged the current foe; they share its XP.
	Hitters      []int `json:",omitempty"`
	MatchID      int   `json:"-" msgpack:",omitempty"`
	RemainingMS  int64 `json:"-" msgpack:",omitempty"`
	OpponentAway bool  `json:"-" msgpack:",omitempty"`
	OpponentID   int64 `json:"-" msgpack:",omitempty"`
}

type Player struct {
	ID             int64
	Name           string
	Appearance     int `json:",omitempty" msgpack:",omitempty"`
	Pos            Pos
	Dir            int
	Party, Storage []Monster
	NextID, Money  int
	Bag            [len(Items)]int
	Badges         [7]bool
	GymRecords     [7]GymRecord
	Streak         Streak `json:"-" msgpack:"-"`
	Visits         uint64
	Seen, Caught   uint64
	SeenHigh       uint64 `json:"SeenHigh,omitempty" msgpack:"SeenHigh,omitempty"`
	CaughtHigh     uint64 `json:"CaughtHigh,omitempty" msgpack:"CaughtHigh,omitempty"`
	// EarlierDuels are totals from before individual duels were recorded. They no longer change.
	EarlierDuels DuelStats `json:"Duels,omitzero" msgpack:",omitempty"`
	// DuelWins is the rider's lifetime duel wins: the duels won in their recorded duel
	// history plus EarlierDuels.Wins. The server reads it from that history when the rider
	// connects and after each duel, so the client can show progress; it is never saved.
	DuelWins int `json:"-" msgpack:",omitempty"`
	// Respawn is where the player last stood when a nurse healed them. Nil means Start.
	Respawn    *Pos `json:",omitempty"`
	RespawnDir int  `json:",omitempty"`
	// TrainerWins counts the rider's victories over each ordinary trainer, by Trainer.ID; it
	// picks the team of their next rematch (see Trainer.Rematch). Trainers never beaten
	// have no entry.
	TrainerWins map[int]int `json:",omitempty" msgpack:"-"`
	Battle      *Battle
	Turn        int
	// UnseenDuel is a recorded duel that ended while the rider was away. Its results
	// screen is shown, and this cleared, when they next connect.
	UnseenDuel int64 `json:"-" msgpack:"-"`
}

const recentGymBattles = 10

type GymRecord struct {
	Wins, Losses, CurrentStreak, LongestStreak int
	Recent                                     []string
}

func (r GymRecord) summary() string {
	total := r.Wins + r.Losses
	percent := 0.0
	if total > 0 {
		percent = 100 * float64(r.Wins) / float64(total)
	}
	recent := "—"
	if len(r.Recent) > 0 {
		recent = strings.Join(r.Recent, " ")
	}
	return fmt.Sprintf("Gym record: %dW–%dL (%.1f%%), streak %d, best %d. Recent: %s",
		r.Wins, r.Losses, percent, r.CurrentStreak, r.LongestStreak, recent)
}

func (r *GymRecord) add(win bool) {
	outcome := "L"
	if win {
		outcome = "W"
		r.Wins++
		r.CurrentStreak++
		r.LongestStreak = max(r.LongestStreak, r.CurrentStreak)
	} else {
		r.Losses++
		r.CurrentStreak = 0
	}
	r.Recent = append([]string{outcome}, r.Recent...)
	if len(r.Recent) > recentGymBattles {
		r.Recent = r.Recent[:recentGymBattles]
	}
}

func NewPlayer() Player {
	p := Player{Money: 140, NextID: 1, Bag: [len(Items)]int{1, 0, 3}}
	p.Enter(Start)
	return p
}

func (p *Player) Enter(pos Pos) {
	p.Pos = pos
	p.MarkCurrentVisit()
}

func (p *Player) MarkCurrentVisit() {
	id := p.Pos.Map
	if id < 0 || id >= len(World) {
		return
	}
	id = districtID(id)
	if id >= 0 && id < 64 && id < len(World) && World[id].Region != nil {
		p.Visits |= uint64(1) << id
	}
}

func (p Player) Clone() Player {
	p.Party = slices.Clone(p.Party)
	p.Storage = slices.Clone(p.Storage)
	p.TrainerWins = maps.Clone(p.TrainerWins)
	for i := range p.GymRecords {
		p.GymRecords[i].Recent = slices.Clone(p.GymRecords[i].Recent)
	}
	if p.Battle != nil {
		b := *p.Battle
		b.Foes = slices.Clone(b.Foes)
		b.Log = slices.Clone(b.Log)
		b.Hitters = slices.Clone(b.Hitters)
		p.Battle = &b
	}
	return p
}

type Result struct {
	Text, Panel, Sound string
	Travel             bool `msgpack:",omitempty"`
	// Speaker is who says Text: an NPC's name from World, or "Sign" for a signpost. It is
	// empty when Text is a system message, such as a purchase or a catch.
	Speaker string       `msgpack:",omitempty"`
	Outcome int          `msgpack:",omitempty"`
	Beats   []BattleBeat `msgpack:",omitempty"`
	Duel    *DuelSummary `msgpack:",omitempty"`
	// Offer is an NPC trainer's challenge, shown with Text as its greeting or refusal.
	Offer *BattleOffer `msgpack:",omitempty"`
}

func reject(msg string) (Result, error) { return Result{}, errors.New(msg) }

// Speech is an NPC's reply that turns an action down, such as a gym leader whose badge the
// rider already has. Like any refusal it changes nothing, but it has a speaker.
type Speech struct{ Speaker, Text string }

func (s Speech) Error() string { return s.Text }

// SignSpeaker is the heading for text read from a signpost.
const SignSpeaker = "Sign"

func (p *Player) Act(op, a, turn int, now time.Time) (Result, error) {
	return p.ActWithXP(op, a, turn, now, 1, nil)
}

// ActWithXP is Act with battle experience scaled by xpMultiplier, among the NPCs of crowd
// where they stand now.
func (p *Player) ActWithXP(op, a, turn int, now time.Time, xpMultiplier float64, crowd *Crowd) (Result, error) {
	if op == ActAppearance && p.Battle == nil {
		if _, ok := FindLook(a); !ok {
			return reject("That appearance is unavailable.")
		}
		p.Appearance = a
		return Result{Text: "Appearance saved.", Sound: "select"}, nil
	}
	if len(p.Party) == 0 {
		if op != ActStarter || a < 0 || a > 2 {
			return reject("Choose a starter first.")
		}
		starter := createMonster(p.NextID, a, 5)
		starter.Origin = Origin{Kind: OriginStarter, Map: p.Pos.Map}
		p.Party = append(p.Party, starter)
		p.recordCapture(a)
		p.NextID++
		return Result{Text: "Your journey starts here. Head east for wild monsters.", Sound: "select"}, nil
	}
	if p.Battle != nil {
		if op < ActAttack || op > ActFlee || turn != p.Turn {
			return reject("That action is not available on this turn.")
		}
		res, err := p.battleAction(op, a, now, xpMultiplier)
		if err == nil {
			if p.Battle == nil {
				for i := range p.Party {
					p.Party[i].Combat = combatStats{}
				}
			}
			p.Turn++
		}
		return res, err
	}
	switch op {
	case ActLearn:
		m, id, ok := p.NextLesson()
		if !ok || turn != p.Turn || a < 0 || a > len(m.PP) {
			return reject("That move choice is no longer available.")
		}
		m.clearPending(id)
		p.Turn++
		if a == len(m.PP) {
			return Result{Text: "Kept the current moves.", Panel: "lessons", Sound: "select"}, nil
		}
		m.Learned[a], m.PP[a] = id+1, Moves[id].PP
		return Result{Text: "Learned " + Moves[id].Name + ".", Panel: "lessons", Sound: "select"}, nil
	case ActMove:
		if a < 0 || a >= len(DX) {
			return reject("Invalid direction.")
		}
		p.Dir = a
		dest, ok := crowd.Map(p.Pos.Map).Step(p.Pos, a)
		if !ok {
			return Result{}, nil
		}
		p.Enter(dest)
		if species, level, found := Encounter(dest); found {
			p.startBattle("Wild "+Dex[species].Name, true, -1, Trainer{Team: []int{species}, Level: level})
			return Result{Sound: "encounter"}, nil
		}
	case ActTalk:
		m := crowd.Map(p.Pos.Map)
		n, npc := p.neighbor(m, "")
		if npc == nil {
			if m.Tile(p.Pos.X+DX[p.Dir], p.Pos.Y+DY[p.Dir]) == SignTile {
				return Result{Speaker: SignSpeaker, Text: m.Name + " — " + m.Subtitle + ". " + Directions(p.Pos.Map), Sound: "select"}, nil
			}
			return reject("Move next to someone to interact.")
		}
		switch npc.Role {
		case "heal":
			p.heal()
			spot := p.Pos
			p.Respawn, p.RespawnDir = &spot, p.Dir
			return Result{Speaker: npc.Name, Text: npc.Text, Sound: "heal"}, nil
		case "shop":
			return Result{Speaker: npc.Name, Text: npc.Text, Panel: "shop", Sound: "select"}, nil
		case "trainer":
			o, _ := p.offer(n)
			text := o.Greeting
			if o.Reason != "" {
				text = o.Reason
			}
			return Result{Speaker: npc.Name, Text: text, Offer: &o, Sound: "select"}, nil
		default:
			return Result{Speaker: npc.Name, Text: npc.Text, Sound: "select"}, nil
		}
	case ActBattle:
		return p.acceptBattle(crowd.Map(p.Pos.Map), a, turn)
	case ActBuy:
		if _, npc := p.neighbor(crowd.Map(p.Pos.Map), "shop"); npc == nil || a < 0 || a >= len(Items) {
			return reject("Items can only be bought next to a shop clerk.")
		}
		if p.Bag[a] >= ItemStackMax || p.Money < Items[a].Price {
			return reject("Not enough cash or room in your bag.")
		}
		p.Bag[a]++
		p.Money -= Items[a].Price
		return Result{Text: "Bought " + Items[a].Name + ".", Panel: "shop", Sound: "money"}, nil
	case ActUse, ActItem:
		// Outside battle, ActItem takes ItemTarget(item, monster) with the current turn;
		// ActUse is older clients' Tonic, its arg a monster ID. Only success spends the item.
		item, id := 2, a
		if op == ActItem {
			if turn != p.Turn {
				return reject("That action is not available on this turn.")
			}
			item, id = a&0xff, a>>8
		}
		if item >= len(Items) || p.Bag[item] == 0 {
			return reject("You don't have that item.")
		}
		i := find(p.Party, id)
		if i < 0 || !useItem(&p.Party[i], Items[item]) {
			return reject(Items[item].targetError("party monster"))
		}
		p.Bag[item]--
		return Result{Text: "Used a " + Items[item].Name + ".", Panel: "party", Sound: "heal"}, nil
	case ActLead, ActDeposit:
		i := find(p.Party, a)
		if i < 0 {
			return reject("That monster isn't in your Party.")
		}
		if op == ActLead {
			p.Party[0], p.Party[i] = p.Party[i], p.Party[0]
		} else {
			if len(p.Party) == 1 || len(p.Storage) >= StorageMax || p.firstHealthy(i) < 0 {
				return reject("Keep a conscious monster in your Party and room in Storage.")
			}
			name := Dex[p.Party[i].Species].Name
			p.Storage = append(p.Storage, p.Party[i])
			p.Party = slices.Delete(p.Party, i, i+1)
			return Result{Text: "Moved " + name + " to Storage.", Panel: "party", Sound: "select"}, nil
		}
		return Result{Text: Dex[p.Party[0].Species].Name + " now leads your Party.", Panel: "party", Sound: "select"}, nil
	case ActWithdraw:
		i := find(p.Storage, a)
		if i < 0 {
			return reject("That monster isn't in Storage.")
		}
		if len(p.Party) >= PartyMax {
			return reject("Your Party is full. Move a monster to Storage first.")
		}
		name := Dex[p.Storage[i].Species].Name
		p.Party = append(p.Party, p.Storage[i])
		p.Storage = slices.Delete(p.Storage, i, i+1)
		return Result{Text: "Added " + name + " to your Party.", Panel: "party", Sound: "select"}, nil
	default:
		return reject("That action is not available outside battle.")
	}
	return Result{}, nil
}

func find(list []Monster, id int) int {
	return slices.IndexFunc(list, func(m Monster) bool { return m.ID == id })
}

// nurseName names the nurse who works on map id, or in its town's clinic; respawn points
// are always in front of one.
func nurseName(id int) string {
	for _, m := range []int{id, RoomOf(districtID(id), "clinic")} {
		if m < 0 {
			continue
		}
		for _, n := range World[m].NPCs {
			if n.Role == "heal" {
				return n.Name
			}
		}
	}
	return "A nurse"
}

func (p *Player) neighbor(m Map, role string) (int, *NPC) {
	best := -1
	for i := range m.NPCs {
		n := &m.NPCs[i]
		if role != "" && n.Role != role {
			continue
		}
		for d := range DX {
			if !m.Reaches(p.Pos.X, p.Pos.Y, d, *n) {
				continue
			}
			if d == p.Dir {
				return i, n
			}
			best = i
		}
	}
	if best >= 0 {
		return best, &m.NPCs[best]
	}
	return -1, nil
}

// HasLocalInteraction gives existing NPCs, where they stand in crowd, and signs priority
// over nearby riders.
func (p *Player) HasLocalInteraction(crowd *Crowd) bool {
	return p.Interacts(crowd.Map(p.Pos.Map))
}

// Interacts is whether Interact reaches an NPC or a sign on m, the rider's map with its NPCs
// where they stand, by ActTalk's rules.
func (p *Player) Interacts(m Map) bool {
	_, npc := p.neighbor(m, "")
	return npc != nil || m.Tile(p.Pos.X+DX[p.Dir], p.Pos.Y+DY[p.Dir]) == SignTile
}

func (p *Player) firstHealthy(exclude int) int {
	for i, m := range p.Party {
		if i != exclude && m.HP > 0 {
			return i
		}
	}
	return -1
}
func (p *Player) heal() {
	for i := range p.Party {
		p.Party[i].Heal()
	}
}
func (p *Player) startBattle(title string, wild bool, index int, t Trainer) {
	p.Turn++
	b := &Battle{Title: title, Wild: wild, Trainer: index, Badge: t.Badge, Prize: t.Prize, Active: p.firstHealthy(-1), Log: []string{title + " challenges you!"}}
	if wild {
		b.Log[0] = title + " appeared!"
	}
	for i, id := range t.Team {
		b.Foes = append(b.Foes, createMonster(0, id, t.Level+i))
	}
	p.recordSeen(t.Team[0])
	p.Battle = b
}

func (p Player) allBadges() bool {
	for _, earned := range p.Badges {
		if !earned {
			return false
		}
	}
	return true
}

// RematchMoves returns the four latest distinct moves a species has learned by level.
// Rematch opponents start with their more advanced lessons without changing ordinary
// wild encounters or existing player move progression.
func RematchMoves(species, level int) []int {
	if species < 0 || species >= len(Dex) {
		return nil
	}
	var available []int
	for _, lesson := range Dex[species].Lessons {
		if lesson.Level <= level && !slices.Contains(available, lesson.Move) {
			available = append(available, lesson.Move)
		}
	}
	if len(available) > len(Monster{}.PP) {
		available = available[len(available)-len(Monster{}.PP):]
	}
	return available
}

func NewRematchMonster(species, level int) Monster {
	m := Monster{Species: species, Level: level}
	for slot, move := range RematchMoves(species, level) {
		m.Learned[slot] = move + 1
	}
	m.Heal()
	return m
}

// rematchID is the Trainer.ID whose rematch wins a victory in trainer battle b counts
// toward: the ordinary trainer, or the gym's rematch team when b is a gym rematch. A
// first-time gym victory counts toward none.
func (p *Player) rematchID(b *Battle) int {
	if b.Badge > 0 {
		for _, r := range GymRematches {
			if b.Rematch && r.Badge == b.Badge {
				return r.ID
			}
		}
		return 0
	}
	return Trainers[p.Pos.Map][b.Trainer].ID
}

func (p *Player) recordGymBattle(b *Battle, win bool) string {
	if b == nil || b.Badge < 1 || b.Badge > len(p.GymRecords) {
		return ""
	}
	record := &p.GymRecords[b.Badge-1]
	record.add(win)
	return record.summary()
}

// ItemTarget is ActItem's argument for using item on the party monster with ID monster,
// or on the active monster when monster is 0.
func ItemTarget(item, monster int) int { return monster<<8 | item }

// useItem uses the healing or reviving item on m if the item can help it. A revived
// monster comes back without the battle boosts or condition it fainted with.
func useItem(m *Monster, item Item) bool {
	if !item.CanUse(*m) {
		return false
	}
	switch {
	case item.Revives():
		m.HP, m.Combat = ReviveHP(*m), combatStats{}
	case item.Full:
		m.HP = m.MaxHP()
	default:
		m.HP = min(m.MaxHP(), m.HP+item.Heal)
	}
	return true
}

// targetError is why the item was refused for the monster named by who.
func (i Item) targetError(who string) string {
	if i.Revives() {
		return "A " + i.Name + " needs a fainted " + who + "."
	}
	return "A tonic needs an injured, conscious " + who + "."
}

func CaptureChance(m Monster, item Item) int {
	hp := m.MaxHP()
	return min(catchMax, max(catchMin, Dex[m.Species].Catch*(catchMaxHPScale*hp-catchHPWeight*m.HP)*item.Catch/(catchBase*catchMaxHPScale*hp)))
}

func (p *Player) throwSnare(enemy Monster, item, roll int) (Result, bool) {
	p.Bag[item]--
	if roll >= CaptureChance(enemy, Items[item]) {
		return Result{}, false
	}
	enemy.ID = p.NextID
	enemy.Combat = combatStats{}
	enemy.Origin = Origin{Kind: OriginCaught, Map: p.Pos.Map}
	p.recordCapture(enemy.Species)
	p.NextID++
	text := "Caught " + Dex[enemy.Species].Name + "!"
	if len(p.Party) < PartyMax {
		p.Party = append(p.Party, enemy)
	} else {
		p.Storage = append(p.Storage, enemy)
		text += " Your Party is full, so it went to Storage."
	}
	p.Battle = nil
	return Result{Text: text, Sound: "capture"}, true
}

func Damage(attacker, defender Monster, mv Move, variation int, crit bool) int {
	effectiveness := Effect[mv.Type][Dex[defender.Species].Type]
	if effectiveness == 0 {
		return 0
	}
	base := 2 + (8+attacker.Level)*mv.Power*attacker.attack()/(35*defender.defense())
	if crit {
		base = base * 3 / 2
	}
	return max(1, base*effectiveness*variation/10000)
}

var struggle = Move{Name: "Struggle", Type: Normal, Power: 23, Aim: 100}

func moveFor(m *Monster, slot int) (Move, bool) {
	list := m.Moves()
	if slot == 4 {
		for i := range list {
			if m.PP[i] > 0 {
				return Move{}, false
			}
		}
		return struggle, true
	}
	if slot < 0 || slot >= len(list) || m.PP[slot] <= 0 {
		return Move{}, false
	}
	return Moves[list[slot]], true
}

func chooseMove(m, target *Monster) int {
	best, score := 4, -1
	for i := range m.Moves() {
		if mv, ok := moveFor(m, i); ok {
			s := 0
			if mv.Power > 0 {
				s = Damage(*m, *target, mv, 93, false) * mv.Aim
			} else if mv.Effect == Heal && m.HP*3 < m.MaxHP() || mv.Effect == Sleep && target.Combat.Condition == Plain && rand.IntN(4) == 0 {
				s = 10000
			}
			if s > score {
				best, score = i, s
			}
		}
	}
	return best
}

func strike(m, target *Monster, slot, side int) (line string, beat BattleBeat) {
	mv, ok := moveFor(m, slot)
	if !ok {
		return "", BattleBeat{}
	}
	name := Dex[m.Species].Name
	beat = BattleBeat{Kind: BeatStrike, Side: side, Monster: *target, Text: name + " used " + mv.Name + "."}
	health := m.HP
	defer func() {
		if m.HP != health {
			beat.SelfHP = m.HP // Recoil and poison cannot KO.
		}
	}()
	status, asleep := conditionAction(m)
	if asleep {
		beat.Text, beat.Detail, beat.Asleep = name+" fell asleep.", status, true
		return name + ": " + status, beat
	}
	if m.Combat.Condition == Burn || m.Combat.Condition == PoisonStatus {
		defer func() {
			m.Combat.Actions--
			if m.Combat.Actions == 0 {
				m.Combat.Condition = Plain
			}
		}()
	}
	if slot != 4 {
		m.PP[slot]--
		beat.Move = m.Moves()[slot] + 1
	}
	if rand.IntN(100) >= min(100, stage(mv.Aim, m.Combat.Aim)) {
		beat.Detail, beat.Miss = status+"It missed!", true
		return name + " missed with " + mv.Name + ".", beat
	}
	if mv.Power == 0 {
		beat.Detail = status + applyTechnique(m, target, mv.Effect, 0, 0)
		return beat.Text + " " + beat.Detail, beat
	}
	crit := rand.IntN(100) < 8
	dmg := Damage(*m, *target, mv, 85+rand.IntN(16), crit)
	target.HP = max(0, target.HP-dmg)
	beat.Monster = *target
	beat.Element = int(mv.Type) + 1
	beat.Detail = status
	result := fmt.Sprintf("%s used %s (%d damage).", name, mv.Name, dmg)
	if crit {
		beat.Crit = true
		result += " Critical!"
		beat.Detail += "Critical hit! "
	}
	effectiveness := Effect[mv.Type][Dex[target.Species].Type]
	if effectiveness != 0 {
		if detail := applyTechnique(m, target, mv.Effect, dmg, rand.IntN(100)); detail != "" {
			beat.Detail += " " + detail
			result += " " + detail
		}
	}
	switch effectiveness {
	case 200:
		result += " Super effective!"
		beat.Detail += "Super effective!"
	case 50:
		result += " Not very effective."
		beat.Detail += "Not very effective."
	case 0:
		result += " It has no effect."
		beat.Detail += "No effect."
	}
	return result, beat
}

// DefeatXP is the experience for defeating m in a wild or trainer battle.
func DefeatXP(m Monster) int { return 14 + m.Level*8 }

// shareXP splits a defeated foe's XP evenly, rounding up, between the conscious party
// monsters that damaged it, starting with the active one. It returns the rewards' beats,
// the total streak bonus and a summary such as "Smog gained 24 XP and reached level 6!".
func (p *Player) shareXP(xp int, multiplier float64, cue *string) ([]BattleBeat, int, string) {
	b := p.Battle
	earners := []int{b.Active}
	for _, id := range b.Hitters {
		if i := find(p.Party, id); i >= 0 && i != b.Active && p.Party[i].HP > 0 {
			earners = append(earners, i)
		}
	}
	share, bonus := streakXP((xp+len(earners)-1)/len(earners), multiplier)
	enemy := Dex[b.Foes[b.Enemy].Species].Name
	if len(earners) == 1 {
		b.Log = append(b.Log, fmt.Sprintf("%s fainted. You earned %d XP.", enemy, share))
	} else {
		b.Log = append(b.Log, fmt.Sprintf("%s fainted. %d monsters shared %d XP.", enemy, len(earners), share*len(earners)))
	}
	var beats []BattleBeat
	var summary []string
	for _, i := range earners {
		m := &p.Party[i]
		name := Dex[m.Species].Name
		reward := BattleBeat{Kind: BeatXP, Text: fmt.Sprintf("%s earned %d XP!", name, share), Value: share}
		if bonus != 0 {
			reward.Text += fmt.Sprintf(" (+%d streak bonus)", bonus)
		}
		gained := fmt.Sprintf("%s gained %d XP.", name, share)
		if m.Earn(share) {
			b.Log = append(b.Log, fmt.Sprintf("%s reached level %d!", name, m.Level))
			*cue = "level"
			reward.Detail = b.Log[len(b.Log)-1]
			gained = fmt.Sprintf("%s gained %d XP and reached level %d!", name, share, m.Level)
		}
		reward.Monster = *m
		beats = append(beats, reward)
		summary = append(summary, gained)
	}
	return beats, bonus * len(earners), strings.Join(summary, " ")
}

func (p *Player) battleAction(op, a int, now time.Time, xpMultiplier float64) (Result, error) {
	b := p.Battle
	m, enemy := &p.Party[b.Active], &b.Foes[b.Enemy]
	if m.HP == 0 && op != ActSwitch {
		return reject("Switch to a conscious monster.")
	}
	cue := "" // the client sounds each beat; this is the battle's outcome, if any
	var beats []BattleBeat
	hit := func(attacker, target *Monster, slot, side int) {
		before := target.HP
		line, beat := strike(attacker, target, slot, side)
		if side == 1 && target.HP < before && !slices.Contains(b.Hitters, attacker.ID) {
			b.Hitters = append(b.Hitters, attacker.ID)
		}
		b.Log = append(b.Log, line)
		beats = append(beats, beat)
	}
	if op == ActAttack {
		if _, ok := moveFor(m, a); !ok {
			return reject("That move is unavailable.")
		}
		b.Log = nil
		slot := chooseMove(enemy, m)
		if firstAttack(m, enemy, a, slot) {
			hit(m, enemy, a, 1)
			if enemy.HP > 0 {
				hit(enemy, m, slot, 0)
			}
		} else {
			hit(enemy, m, slot, 0)
			if m.HP > 0 {
				hit(m, enemy, a, 1)
			}
		}
	} else {
		switch op {
		case ActSwitch:
			i := find(p.Party, a)
			if i < 0 || i == b.Active || p.Party[i].HP == 0 {
				return reject("Choose a different conscious party monster.")
			}
			b.Active = i
			b.Log = []string{"Go, " + Dex[p.Party[i].Species].Name + "!"}
			beats = append(beats, BattleBeat{Kind: BeatSend, Side: 0, Monster: p.Party[i], Text: b.Log[0]})
			if m.HP == 0 {
				return Result{Sound: "select", Beats: beats}, nil
			}
			m = &p.Party[i]
		case ActItem:
			a, target := a&0xff, a>>8
			if a >= len(Items) || p.Bag[a] == 0 {
				return reject("You don't have that item.")
			}
			if Items[a].Catch > 0 {
				if target != 0 {
					return reject("Snares are thrown at the opposing monster.")
				}
				if !b.Wild {
					return reject("Only wild monsters can be caught.")
				}
				if len(p.Party) >= PartyMax && len(p.Storage) >= StorageMax {
					return reject("Your Party and Storage are full.")
				}
				if res, caught := p.throwSnare(*enemy, a, rand.IntN(100)); caught {
					res.Beats = []BattleBeat{{Kind: BeatCapture, Side: 1, Text: "You threw a " + Items[a].Name + ".", Detail: res.Text, Value: 1 + a}}
					return res, nil
				}
				b.Log = []string{"The monster broke free!"}
				beats = append(beats, BattleBeat{Kind: BeatCapture, Side: 1, Text: "You threw a " + Items[a].Name + ".", Detail: b.Log[0], Value: -1 - a})
			} else {
				healed := m
				if target != 0 {
					i := find(p.Party, target)
					if i < 0 {
						return reject("That monster isn't in your Party.")
					}
					healed = &p.Party[i]
				}
				if !useItem(healed, Items[a]) {
					return reject(Items[a].targetError("monster"))
				}
				p.Bag[a]--
				b.Log = []string{"Used a " + Items[a].Name + "."}
				if healed != m {
					b.Log[0] = "Used a " + Items[a].Name + " on " + Dex[healed.Species].Name + "."
				}
				beats = append(beats, BattleBeat{Kind: BeatHeal, Side: 0, Monster: *healed, Text: b.Log[0]})
			}
		case ActFlee:
			if !b.Wild {
				return reject("You can't run from a trainer battle.")
			}
			p.Battle = nil
			return Result{Text: "Got away safely!", Sound: "select", Outcome: OutcomeEscape}, nil
		}
		hit(enemy, m, chooseMove(enemy, m), 0)
	}
	if enemy.HP == 0 {
		beats = append(beats, faintBeat(*enemy, 1))
		rewards, bonus, gained := p.shareXP(DefeatXP(*enemy), xpMultiplier, &cue)
		beats = append(beats, rewards...)
		b.Hitters = nil
		b.Enemy++
		if b.Enemy == len(b.Foes) {
			prize := b.Prize
			if b.Wild {
				prize = 8 + enemy.Level*3
			} else if id := p.rematchID(b); id != 0 {
				if p.TrainerWins == nil {
					p.TrainerWins = map[int]int{}
				}
				p.TrainerWins[id]++
			}
			p.Money += prize
			// One summary of the rewards, read once at the end, rather than a message each.
			text := fmt.Sprintf("Victory! +$%d. %s", prize, gained)
			if bonus != 0 {
				text += fmt.Sprintf(" Streak bonus: +%d XP.", bonus)
			}
			if b.Badge > 0 && !p.Badges[b.Badge-1] {
				p.Badges[b.Badge-1] = true
				text += " You earned the " + BadgeNames[b.Badge-1] + " badge!"
				cue = "badge"
			}
			if summary := p.recordGymBattle(b, true); summary != "" {
				text += " " + summary
			}
			if _, _, pending := p.NextLesson(); pending {
				text += " A move is ready to learn in Menu."
			}
			p.Battle = nil
			if cue != "level" && cue != "badge" {
				cue = "victory"
			}
			return Result{Text: text, Sound: cue, Beats: beats}, nil
		}
		p.recordSeen(b.Foes[b.Enemy].Species)
		b.Log = append(b.Log, b.Title+" sent out "+Dex[b.Foes[b.Enemy].Species].Name+".")
		beats = append(beats, BattleBeat{Kind: BeatSend, Side: 1, Monster: b.Foes[b.Enemy], Text: b.Log[len(b.Log)-1]})
	}
	if m.HP == 0 {
		beats = append(beats, faintBeat(*m, 0))
		if p.firstHealthy(-1) < 0 {
			summary := p.recordGymBattle(b, false)
			p.Battle = nil
			if p.Respawn != nil {
				p.Enter(*p.Respawn)
				p.Dir = p.RespawnDir
			} else {
				p.Enter(Clinic())
				p.Dir = North
			}
			p.heal()
			text := "You woke up in the " + World[p.Pos.Map].Name + ". " + nurseName(p.Pos.Map) + " healed your party."
			if summary != "" {
				text += " " + summary
			}
			return Result{Text: text, Outcome: OutcomeDefeat, Beats: beats}, nil
		}
		b.Log = append(b.Log, "Your monster fainted. Choose a replacement.")
	}
	return Result{Sound: cue, Beats: beats}, nil
}
