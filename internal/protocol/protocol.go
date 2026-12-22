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
type Intent struct{ Op, Arg, Turn, Seq int }

func Encode(i Intent) ([]byte, error) {
	if i.Seq != 0 {
		return msgpack.Marshal([4]int{i.Op, i.Arg, i.Turn, i.Seq})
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
	if _, err := dec.PeekCode(); err != io.EOF || fields[0] < game.ActMove || fields[0] > game.ActAppearance {
		return Intent{}, bad
	}
	if raw[0] == 0x94 && (fields[0] != game.ActMove || fields[3] == 0) {
		return Intent{}, bad
	}
	return Intent{fields[0], fields[1], fields[2], fields[3]}, nil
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
)

type MoveAck struct {
	Seq      int
	Rejected int
	ServerUS int64 // Time from WebSocket receipt through movement processing (includes tick wait).
}

type Avatar struct {
	ID         int64
	Name       string
	Pos        game.Pos
	Dir        int
	Appearance int `msgpack:",omitempty"`
}

type Message struct {
	_msgpack struct{} `msgpack:",omitempty"`
	Kind     int
	Player   *game.Player
	Pos      *game.Pos
	Dir      int
	Nearby   []Avatar
	Left     []int64
	Reset    bool
	Visits   uint64
	Result   *game.Result
	Error    string
	From     *Avatar
	Move     *MoveAck
	ProbeID  int
}
