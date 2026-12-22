package protocol

import (
	"bytes"
	"errors"
	"io"

	"github.com/vmihailenco/msgpack/v5"
	"lowtide/internal/game"
)

const MaxIntent = 32

const Probe = game.ActDecline + 1

// Seq is a connection-local movement sequence (zero for legacy movement).
// Probe echoes Arg.
type Intent struct{ Op, Arg, Turn, Seq, Match int }

func Encode(i Intent) ([]byte, error) {
	if i.Seq != 0 {
		return msgpack.Marshal([4]int{i.Op, i.Arg, i.Turn, i.Seq})
	}
	if i.Match != 0 {
		return msgpack.Marshal([4]int{i.Op, i.Arg, i.Turn, i.Match})
	}
	return msgpack.Marshal([3]int{i.Op, i.Arg, i.Turn})
}

func Decode(raw []byte) (Intent, error) {
	bad := errors.New("invalid gameplay packet")
	if len(raw) == 0 || len(raw) > MaxIntent || raw[0] != 0x93 && raw[0] != 0x94 {
		return Intent{}, bad
	}
	dec := msgpack.NewDecoder(bytes.NewReader(raw[1:]))
	var fields [4]int
	for i := range int(raw[0] - 0x90) {
		code, err := dec.PeekCode()
		if err != nil || !(code <= 0x7f || code >= 0xcc && code <= 0xd3) {
			return Intent{}, bad
		}
		value, err := dec.DecodeInt64()
		if err != nil || value < 0 || value > 1<<31-1 {
			return Intent{}, bad
		}
		fields[i] = int(value)
	}
	if _, err := dec.PeekCode(); err != io.EOF || fields[0] < game.ActMove || fields[0] > game.ActCancelInvite {
		return Intent{}, bad
	}
	i := Intent{Op: fields[0], Arg: fields[1], Turn: fields[2]}
	if raw[0] == 0x94 {
		if fields[3] == 0 {
			return Intent{}, bad
		}
		switch i.Op {
		case game.ActMove:
			i.Seq = fields[3]
		case game.ActAttack, game.ActSwitch, game.ActFlee:
			i.Match = fields[3]
		default:
			return Intent{}, bad
		}
	}
	return i, nil
}

const (
	State = iota + 1
	World
	Error
	Invite
	// Replaced is the last message on a connection superseded by the same rider
	// connecting elsewhere; the client waits for the player instead of reconnecting.
	Replaced
	ProbeReply
	OnlineList
	Interaction
	TrainerProfile
)

type MoveAck struct {
	Seq      int
	Rejected int
	ServerUS int64 // Time from WebSocket receipt through movement processing (includes tick wait).
}

type Avatar struct {
	_msgpack   struct{} `msgpack:",omitempty"`
	ID         int64
	Name       string
	Pos        game.Pos
	Dir        int
	Appearance int
	Battling   bool
}

// AvatarStep is sent only within the recipient's current map.
type AvatarStep struct {
	_msgpack  struct{} `msgpack:",as_array"`
	ID        int64
	X, Y, Dir int
}

type Presence struct {
	ID                      int64
	Name                    string
	Appearance, Map, Badges int
	Battling                bool
}

type Profile struct {
	Presence
	Caught int
	Duels  game.DuelStats
}

type Challenge struct {
	Rider       Presence
	ID          int
	Outgoing    bool
	RemainingMS int64
}

type Message struct {
	_msgpack  struct{} `msgpack:",omitempty"`
	Kind      int
	Player    *game.Player
	Pos       *game.Pos
	Dir       int
	Nearby    []Avatar
	Steps     []AvatarStep
	Left      []int64
	Reset     bool
	Visits    uint64
	Result    *game.Result
	Error     string
	Move      *MoveAck
	ProbeID   int
	Online    int
	Riders    []Presence
	Profile   *Profile
	Challenge *Challenge
	Tick      int64
}
