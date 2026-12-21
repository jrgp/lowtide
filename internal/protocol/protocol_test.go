package protocol

import (
	"bytes"
	"testing"

	"lowtide/internal/game"
)

func TestIntent(t *testing.T) {
	want := Intent{game.ActSwitch, 128, 5000}
	raw, err := Encode(want)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Decode(raw); err != nil || got != want {
		t.Fatalf("decode = %+v, %v", got, err)
	}
	for _, bad := range [][]byte{
		nil, {0xdd, 0xff, 0xff, 0xff, 0xff}, {0x93, 1, 0xc0, 0}, {0x93, 44, 0, 0},
		{0x93, 1, 0, 0xff}, {0x93, 1, 0, 0xcf, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
		append(bytes.Clone(raw), 0), append(bytes.Clone(raw), make([]byte, MaxIntent)...),
	} {
		if _, err := Decode(bad); err == nil {
			t.Fatalf("accepted %x", bad)
		}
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
		if err != nil {
			t.Fatal(err)
		}
		if back, err := Decode(encoded); err != nil || back != i {
			t.Fatalf("round trip: %+v, %v", back, err)
		}
	})
}
