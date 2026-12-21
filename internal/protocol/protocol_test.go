package protocol

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"lowtide/internal/game"
)

func TestIntent(t *testing.T) {
	want := Intent{game.ActSwitch, 128, 5000}
	raw, err := Encode(want)
	require.NoError(t, err)
	got, err := Decode(raw)
	require.NoError(t, err)
	assert.Equal(t, want, got)
	for _, bad := range [][]byte{
		nil, {0xdd, 0xff, 0xff, 0xff, 0xff}, {0x93, 1, 0xc0, 0}, {0x93, 44, 0, 0},
		{0x93, 1, 0, 0xff}, {0x93, 1, 0, 0xcf, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
		append(bytes.Clone(raw), 0), append(bytes.Clone(raw), make([]byte, MaxIntent)...),
	} {
		_, err := Decode(bad)
		assert.Error(t, err, "packet %x", bad)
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
