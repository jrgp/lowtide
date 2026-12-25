package game

const (
	BeatStrike = iota + 1
	BeatFaint
	BeatSend
	BeatHeal
	BeatCapture
	BeatXP
)

// A Result's Outcome tells the client how a battle ended when it needs to know more than
// the text: a defeat's recovery, or an escape that returns to the map without a pause.
const (
	OutcomeDefeat = iota + 1
	OutcomeEscape
)

// BattleBeat describes an already-resolved action, independent of animation timing.
// Side is the affected side: 0 for the local player, 1 for the opponent.
type BattleBeat struct {
	Kind, Side   int
	Text, Detail string
	Monster      Monster
	Value        int
	SelfHP       int `msgpack:",omitempty"`
	Element      int `msgpack:",omitempty"`
	// Miss marks a strike that missed its target, for the client's sound.
	Miss bool `msgpack:",omitempty"`
	// Move is the strike's index in Moves plus one, so the client can play the move's
	// sound; 0 is Struggle. Crit marks a critical hit and Asleep a turn lost to sleep.
	Move   int  `msgpack:",omitempty"`
	Crit   bool `msgpack:",omitempty"`
	Asleep bool `msgpack:",omitempty"`
}

func faintBeat(m Monster, side int) BattleBeat {
	return BattleBeat{Kind: BeatFaint, Side: side, Text: Dex[m.Species].Name + " fainted."}
}
