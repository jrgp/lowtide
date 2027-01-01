package protocol

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vmihailenco/msgpack/v5"

	"lowtide/internal/game"
)

func TestIntent(t *testing.T) {
	for _, want := range []Intent{{Op: game.ActSwitch, Arg: 128, Turn: 5000},
		{Op: game.ActMove, Arg: 2, Turn: 5000}, {Op: game.ActMove, Arg: 2, Seq: 300},
		{Op: game.ActTravelMap, Arg: 0}, {Op: game.ActTravelPlayer, Arg: 98765},
		{Op: Probe, Arg: 6}, {Op: game.ActBattle, Arg: 25<<8 | 1, Turn: 7}, {Op: game.ActTradeConfirm, Arg: 3, Turn: 41},
		{Op: game.ActEmote, Arg: 4, Turn: 9}} {
		raw, err := Encode(want)
		require.NoError(t, err)
		got, err := Decode(raw)
		require.NoError(t, err)
		assert.Equal(t, want, got)
	}
	raw, err := Encode(Intent{Op: game.ActSwitch, Arg: 128, Turn: 5000})
	require.NoError(t, err)
	for _, bad := range [][]byte{
		nil, {0xdd, 0xff, 0xff, 0xff, 0xff}, {0x93, 1, 0xc0, 0}, {0x93, 44, 0, 0}, {0x93, game.ActEmote + 1, 0, 0},
		{0x93, game.ActEmote, 0xff, 0}, {0x94, game.ActEmote, 1, 0, 1},
		{0x94, byte(game.ActTalk), 0, 0, 1}, {0x94, byte(game.ActMove), 2, 0, 0},
		{0x93, 1, 0, 0xff}, {0x93, 1, 0, 0xcf, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
		append(bytes.Clone(raw), 0), append(bytes.Clone(raw), make([]byte, MaxIntent)...),
	} {
		_, err := Decode(bad)
		assert.Error(t, err, "packet %x", bad)
	}
}

func TestNicknamePacket(t *testing.T) {
	for _, want := range []Intent{{Op: game.ActNickname, Nickname: "Zoë"},
		{Op: game.ActNickname, Nickname: strings.Repeat("é", 16)}, {Op: game.ActResetNickname}} {
		raw, err := Encode(want)
		require.NoError(t, err)
		assert.LessOrEqual(t, len(raw), MaxPacket)
		got, err := Decode(raw)
		require.NoError(t, err, "%x", raw)
		assert.Equal(t, want, got)
	}
	op := byte(game.ActNickname)
	for _, raw := range [][]byte{
		{0x92, op, 1}, {0x92, op, 0xc0}, {0x92, op, 0xc4, 1, 'a'},
		{0x92, op, 0xa2, 'a'}, {0x92, op, 0xa1, 0xff}, {0x92, op, 0xa1, 'a', 0},
		{0x92, op, 0xdb, 0xff, 0xff, 0xff, 0xff}, {0x93, op, 0, 0},
		{0x93, game.ActResetNickname, 1, 0}, {0x93, game.ActResetNickname, 0, 1},
	} {
		_, err := Decode(raw)
		assert.Error(t, err, "packet %x", raw)
	}
}

func FuzzDecode(f *testing.F) {
	f.Add([]byte{0x93, byte(game.ActMove), 2, 0})
	f.Add([]byte{0x93, 1, 0, 0xcf})
	f.Fuzz(func(t *testing.T, raw []byte) {
		i, err := Decode(raw)
		if err != nil {
			return
		}
		encoded, err := Encode(i)
		require.NoError(t, err)
		back, err := Decode(encoded)
		require.NoError(t, err)
		assert.Equal(t, i, back)
	})
}

func TestOlderClientsSkipNPCEmotes(t *testing.T) {
	raw, err := msgpack.Marshal(Message{Kind: Emote, NPCEmote: &EmoteBubble{Rider: 4, Emote: 2}})
	require.NoError(t, err)
	// A Message as older clients decode it, without NPCEmote.
	var old struct {
		Kind  int
		Emote *EmoteBubble `msgpack:",omitempty"`
	}
	require.NoError(t, msgpack.Unmarshal(raw, &old))
	assert.Equal(t, Emote, old.Kind)
	assert.Nil(t, old.Emote, "which they ignore")
	var m Message
	require.NoError(t, msgpack.Unmarshal(raw, &m))
	assert.Equal(t, &EmoteBubble{Rider: 4, Emote: 2}, m.NPCEmote)
}
