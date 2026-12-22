package game

const (
	BeatStrike = iota + 1
	BeatFaint
	BeatSend
	BeatHeal
	BeatCapture
	BeatXP
)

const OutcomeDefeat = 1

// BattleBeat describes an already-resolved action, independent of animation timing.
// Side is the affected side: 0 for the local player, 1 for the opponent.
type BattleBeat struct {
	Kind, Side   int
	Text, Detail string
	Monster      Monster
	Value        int
	SelfHP       int `msgpack:",omitempty"`
	Element      int `msgpack:",omitempty"`
}

func faintBeat(m Monster, side int) BattleBeat {
	return BattleBeat{Kind: BeatFaint, Side: side, Text: Dex[m.Species].Name + " fainted."}
}
