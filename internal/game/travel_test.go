package game

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFastTravelLandings(t *testing.T) {
	for _, district := range WorldAtlas().Districts {
		p, ok := MapLanding(district.ID)
		require.True(t, ok, district.Name)
		assert.True(t, Standable(p.Map)(p.X, p.Y), district.Name)
		assert.True(t, canLand(World[p.Map], p.X, p.Y), district.Name)
	}
	_, ok := MapLanding(23)
	assert.False(t, ok)
	// Landings stay outdoors in town: clinics and shops are entered on foot, like gyms.
	for id, m := range World {
		if _, ok := MapLanding(id); ok {
			assert.True(t, m.Outdoors(), m.Name)
		}
		if m.Room > 0 {
			_, ok := MapLanding(id)
			assert.False(t, ok, m.Name)
		}
	}

	// Target is in front of the clinic door. Skip the first candidate to the south
	// because another rider is already standing there.
	target := Pos{0, 7, 11}
	occupied := func(p Pos) bool { return p == (Pos{0, 7, 12}) }
	p, ok := RiderLanding(target, occupied)
	require.True(t, ok)
	assert.Equal(t, Pos{0, 6, 11}, p)
	_, ok = RiderLanding(Pos{0, 19, 10}, occupied) // Old Gus's tile
	assert.False(t, ok)
	_, ok = RiderLanding(Pos{0, 7, 9}, occupied) // the clinic door
	assert.False(t, ok)
	// A rider inside a clinic can be joined there, beside them and never on the door.
	inside := Arrivals(RoomOf(0, "clinic"))[0]
	p, ok = RiderLanding(inside, occupied)
	require.True(t, ok)
	assert.Equal(t, inside.Map, p.Map)
	assert.NotEqual(t, Door, World[p.Map].Tile(p.X, p.Y))
	_, ok = RiderLanding(target, func(Pos) bool { return true })
	assert.False(t, ok)

	// A target in encounter grass can be reached, but never by landing in grass.
	p, ok = RiderLanding(Pos{1, 13, 14}, occupied)
	require.True(t, ok)
	assert.NotEqual(t, Brush, World[p.Map].Tile(p.X, p.Y))
}

func TestFlyingRosterRetainsSerializedIDs(t *testing.T) {
	assert.EqualValues(t, 5, Flying)
	want := map[int]string{43: "Ridget", 51: "Sails", 55: "Suncup", 59: "Vesper", 71: "Reedtip",
		11: "Pip", 46: "Prick", 47: "Kite", 66: "Knack", 76: "Mottle"}
	for id, species := range Dex {
		if name, ok := want[id]; ok {
			assert.Equal(t, name, species.Name)
			assert.Equal(t, Flying, species.Type)
			assert.NotEmpty(t, species.Habitats)
		} else {
			assert.NotEqual(t, Flying, species.Type)
		}
	}
	for id, pp := range map[int]int{55: 20, 56: 12, 57: 12, 58: 12, 59: 6, 77: 16, 81: 8} {
		assert.Equal(t, Flying, Moves[id].Type, "move %d", id)
		assert.Equal(t, pp, Moves[id].PP, "move %d", id)
	}
}

// Catching a bird such as Kite unlocks fast travel.
func TestKiteUnlocksFastTravel(t *testing.T) {
	p := NewPlayer()
	p.Party = []Monster{createMonster(1, 47, 5)}
	assert.True(t, p.CanFly())
}
