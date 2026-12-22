package protocol

import (
	"bytes"
	"errors"
	"io"

	"github.com/vmihailenco/msgpack/v5"
	"lowtide/internal/game"
)

const MaxIntent = 32

type Intent struct{ Op, Arg, Turn int }

func Encode(i Intent) ([]byte, error) { return msgpack.Marshal([3]int{i.Op, i.Arg, i.Turn}) }

func Decode(raw []byte) (Intent, error) {
	bad := errors.New("invalid gameplay packet")
	if len(raw) == 0 || len(raw) > MaxIntent || raw[0] != 0x93 {
		return Intent{}, bad
	}
	dec := msgpack.NewDecoder(bytes.NewReader(raw[1:]))
	fields := [3]int{}
	for i := range fields {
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
	if _, err := dec.PeekCode(); err != io.EOF || fields[0] < game.ActMove || fields[0] > game.ActDecline {
		return Intent{}, bad
	}
	return Intent{fields[0], fields[1], fields[2]}, nil
}

const (
	State = iota + 1
	World
	Error
	Invite
	// Replaced is the last message on a connection superseded by the same rider
	// connecting elsewhere; the client waits for the player instead of reconnecting.
	Replaced
)

type Avatar struct {
	ID   int64
	Name string
	Pos  game.Pos
	Dir  int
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
}
