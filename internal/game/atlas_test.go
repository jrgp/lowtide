package game

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAtlasUsesWorldConnectionsAndFacilities(t *testing.T) {
	a := WorldAtlas()
	require.Len(t, a.Districts, 19)
	for _, d := range a.Districts {
		m := World[d.ID]
		assert.Equal(t, m.Name, d.Name)
		assert.GreaterOrEqual(t, d.X, 0)
		assert.Less(t, d.X, AtlasW)
		assert.GreaterOrEqual(t, d.Y, 0)
		assert.Less(t, d.Y, AtlasH)
		var linked []int
		for _, e := range m.Exits {
			to := e.To.Map
			if World[to].Region != nil {
				linked = append(linked, to)
				continue
			}
			assert.Equal(t, d.ID, a.Parents[to])
			if service := a.Services[to]; service != "" {
				assert.Equal(t, service, World[to].NPCs[0].Role, World[to].Name)
				assert.True(t, service == "heal" && d.Heal || service == "shop" && d.Shop, World[to].Name)
				continue
			}
			badge, gymMap := gymInFacility(to, map[int]bool{})
			assert.Positive(t, d.Badge)
			assert.Equal(t, d.Badge, badge)
			assert.Equal(t, d.Badge, a.Badges[gymMap])
			assert.Equal(t, World[gymMap].Name, d.Gym)
		}
		for _, id := range linked {
			assert.Contains(t, d.Links, id)
		}
		for _, id := range d.Links {
			assert.Contains(t, linked, id)
		}
	}
	assert.True(t, a.Districts[0].Heal)
	assert.True(t, a.Districts[0].Shop)
	assert.Equal(t, 2, a.Districts[1].MinLevel)
	assert.Equal(t, 4, a.Districts[1].MaxLevel)
	assert.Equal(t, 8, a.Districts[2].MinLevel)
	assert.Equal(t, 9, a.Districts[2].MaxLevel)
}

func TestLocalAtlasFollowsTileAndNPCChanges(t *testing.T) {
	a := WorldAtlas()
	m := World[2]
	m.Tiles = append([]int(nil), m.Tiles...)
	m.NPCs = append([]NPC(nil), m.NPCs...)
	m.NPCs[0].X, m.NPCs[0].Y = 9, 13
	m.Tiles[3*m.W+3] = Door
	landmarks := a.Landmarks(m)
	assert.Contains(t, landmarks, Landmark{9.5, 13.5, MarkGuide, "Skipper Wade", m.NPCs[0].Text})
	assert.Contains(t, landmarks, Landmark{4.5, 7.5, MarkHeal, "Key Largo Clinic", "Restores your party for free."})
	assert.Contains(t, landmarks, Landmark{17.5, 7.5, MarkShop, "Key Largo Shop", "Snares and tonics for sale."})
	assert.Contains(t, landmarks, Landmark{26.5, 8.5, MarkGym, "Water Gym", "Leads to Water Gym."})
	assert.Contains(t, landmarks, Landmark{.5, 12, MarkExit, "Sawgrass", "Leads to Sawgrass."})
	assert.Contains(t, landmarks, Landmark{3.5, 3.5, MarkDoor, "Entrance", "Building entrance."})
	for _, l := range landmarks {
		assert.NotEqual(t, "Dockhand Rafe", l.Label, "townsfolk are not marked on the map")
	}
	clinic := World[RoomOf(2, "clinic")]
	n := clinic.NPCs[0]
	assert.Contains(t, a.Landmarks(clinic), Landmark{float64(n.X) + .5, float64(n.Y) + .5, MarkHeal, "Nurse Coral", "Restores your party for free."})
	assert.Contains(t, a.Landmarks(clinic), Landmark{4.5, 8.5, MarkDoor, "Key Largo", "Leads to Key Largo."})
}

func TestVisitsOnlyRecordEnteredLocations(t *testing.T) {
	p := NewPlayer()
	assert.EqualValues(t, 1, p.Visits)
	now := time.Now()
	_, err := p.Act(ActStarter, 0, 0, now)
	require.NoError(t, err)
	p.Pos = Pos{0, 1, 12}
	_, err = p.Act(ActMove, West, 0, now)
	require.NoError(t, err)
	assert.Equal(t, Pos{1, 30, 12}, p.Pos)
	assert.EqualValues(t, 3, p.Visits)
	_, err = p.Act(ActMove, East, 0, now)
	require.NoError(t, err)
	assert.Equal(t, Pos{0, 1, 12}, p.Pos)
	assert.EqualValues(t, 3, p.Visits)
	p.Enter(Pos{7, 8, 13})
	assert.EqualValues(t, 7, p.Visits)
}
