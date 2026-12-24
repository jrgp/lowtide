package client

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"lowtide/internal/game"
	"lowtide/internal/protocol"
	"lowtide/internal/scenery"
)

// keyLargo is a map with a building door at door and its doorstep below it.
const keyLargo = 2

var (
	keyLargoDoor = game.Pos{Map: keyLargo, X: 26, Y: 8}
	keyLargoStep = game.Pos{Map: keyLargo, X: 26, Y: 9}
)

func shownEffects(id int) *effects {
	f := &effects{}
	f.show(id, game.World[id])
	return f
}

// grassStep finds two neighbouring tall grass tiles on map id.
func grassStep(t *testing.T, id int) (game.Pos, game.Pos) {
	m := game.World[id]
	for y := range m.H {
		for x := range m.W - 1 {
			if m.Tile(x, y) == game.Brush && m.Tile(x+1, y) == game.Brush {
				return game.Pos{Map: id, X: x, Y: y}, game.Pos{Map: id, X: x + 1, Y: y}
			}
		}
	}
	t.Fatalf("no tall grass on map %d", id)
	return game.Pos{}, game.Pos{}
}

func TestDoorSwingOpensAndShutsInTime(t *testing.T) {
	now := time.Now()
	d := doorSwing{x: 1, y: 2, open: now, shut: now.Add(300 * time.Millisecond)}
	for _, c := range []struct {
		at    time.Duration
		frame int
		live  bool
	}{
		{-time.Millisecond, scenery.DoorShut, true},
		{0, scenery.DoorAjar, true},
		{doorFrame, scenery.DoorOpen, true},
		{300 * time.Millisecond, scenery.DoorAjar, true},
		{300*time.Millisecond + doorFrame, scenery.DoorShut, false},
	} {
		frame, live := d.frame(now.Add(c.at))
		require.Equal(t, c.frame, frame, c.at)
		require.Equal(t, c.live, live, c.at)
	}
}

func TestDoorSwingsMergeAndStayBounded(t *testing.T) {
	f := shownEffects(keyLargo)
	now := time.Now()
	f.swing(5, 5, now, now.Add(100*time.Millisecond), now)
	f.swing(5, 5, now.Add(50*time.Millisecond), now.Add(400*time.Millisecond), now)
	require.Equal(t, scenery.DoorOpen, f.door(5, 5, now.Add(350*time.Millisecond)), "a second swing keeps the door open")
	for i := range maxSwings + 3 {
		f.swing(i, 0, now, now.Add(time.Duration(i+1)*time.Second), now)
	}
	live := 0
	for _, d := range f.swings {
		if _, ok := d.frame(now); ok {
			live++
		}
	}
	require.Equal(t, maxSwings, live)
	require.Equal(t, scenery.DoorOpen, f.door(maxSwings+2, 0, now.Add(doorFrame)), "the newest swing takes the slot shutting soonest")
	f.show(keyLargo+1, game.World[keyLargo+1])
	require.Equal(t, scenery.DoorShut, f.door(maxSwings+2, 0, now.Add(doorFrame)), "swings end with the map")
}

func TestRustlePartsGrassAndSettles(t *testing.T) {
	from, to := grassStep(t, 1)
	f := shownEffects(from.Map)
	now := time.Now()
	f.stepped(from, to, now)
	require.Equal(t, scenery.GrassRest, f.grass(to.X, to.Y, now.Add(-time.Millisecond)), "nothing stirs before the step")
	require.Equal(t, scenery.GrassParted, f.grass(to.X, to.Y, now))
	require.Equal(t, scenery.GrassRight, f.grass(from.X, from.Y, now))
	require.Equal(t, scenery.GrassLeft, f.grass(from.X, from.Y, now.Add(rustleOut-time.Millisecond)))
	require.Equal(t, scenery.GrassRest, f.grass(from.X, from.Y, now.Add(rustleOut)))
	require.Equal(t, scenery.GrassRest, f.grass(to.X, to.Y, now.Add(rustleIn)))

	f.stepped(game.Pos{Map: from.Map + 1, X: from.X, Y: from.Y}, game.Pos{Map: to.Map + 1, X: to.X, Y: to.Y}, now.Add(time.Second))
	require.Equal(t, scenery.GrassRest, f.grass(to.X, to.Y, now.Add(time.Second)), "steps on other maps are ignored")

	for i := range maxRustles + 5 {
		f.rustle(100+i, 0, now, false)
	}
	stirred := 0
	for i := range maxRustles + 5 {
		if f.grass(100+i, 0, now) != scenery.GrassRest {
			stirred++
		}
	}
	require.Equal(t, maxRustles, stirred, "only the latest rustles are kept")
}

func TestRemoteStepsRustleGrass(t *testing.T) {
	from, to := grassStep(t, 1)
	f := shownEffects(from.Map)
	now := time.Now()
	r := remoteActor{actor: actor{Avatar: protocol.Avatar{ID: 7, Pos: from}}, target: to}
	r.steps[0] = remoteStep{to, 2, now.Add(50 * time.Millisecond)}
	r.n = 1
	require.False(t, r.advance(now, f))
	require.Equal(t, scenery.GrassRest, f.grass(to.X, to.Y, now))
	require.True(t, r.advance(now.Add(60*time.Millisecond), f))
	require.Equal(t, scenery.GrassParted, f.grass(to.X, to.Y, now.Add(60*time.Millisecond)))
	require.Equal(t, scenery.GrassRight, f.grass(from.X, from.Y, now.Add(60*time.Millisecond)))
}

func TestLocalDoorEntryOpensDoorBeforeFade(t *testing.T) {
	f := shownEffects(keyLargo)
	now := time.Now()
	require.False(t, f.enter(keyLargoStep, 2, now), "walking along the wall opens nothing")
	require.True(t, f.enter(keyLargoStep, 3, now))
	require.True(t, f.holdFade(now.Add(doorLead/2)))
	require.False(t, f.holdFade(now.Add(doorLead)), "the fade waits no longer than doorLead")
	require.Equal(t, scenery.DoorAjar, f.door(keyLargoDoor.X, keyLargoDoor.Y, now))
	require.Equal(t, scenery.DoorOpen, f.door(keyLargoDoor.X, keyLargoDoor.Y, now.Add(doorLead)))

	a, ok := f.walkIn(keyLargoStep, now.Add(game.StepInterval))
	require.True(t, ok)
	require.Equal(t, keyLargoDoor, a.Pos)
	require.Equal(t, 3, a.Dir)
	_, ok = f.walkIn(keyLargoStep, now.Add(entryLife))
	require.False(t, ok, "a stalled entry stops drawing the walk in")

	inside := game.World[keyLargo].Exits
	var to game.Pos
	for _, e := range inside {
		if e.X == keyLargoDoor.X && e.Y == keyLargoDoor.Y {
			to = e.To
		}
	}
	f.show(to.Map, game.World[to.Map])
	require.Zero(t, f.entry, "the entry ends once the rider is shown inside")
}

func TestArrivalWalksOutOfTheDoorAndShutsIt(t *testing.T) {
	var inside int
	for _, e := range game.World[keyLargo].Exits {
		if e.X == keyLargoDoor.X && e.Y == keyLargoDoor.Y {
			inside = e.To.Map
		}
	}
	f := shownEffects(keyLargo)
	now := time.Now()
	at := now.Add(arriveDelay)
	rider := actor{Avatar: protocol.Avatar{Pos: keyLargoStep, Dir: 0}}
	_, ok := f.arrive(rider, inside+100, at, now)
	require.False(t, ok, "only a door leading back where the rider came from counts")
	a, ok := f.arrive(rider, inside, at, now)
	require.True(t, ok)
	require.Equal(t, keyLargoStep, a.Pos, "the arrival never moves the rider's real position")
	x, y := a.point(at)
	require.Equal(t, float64(keyLargoDoor.X), x)
	require.Equal(t, float64(keyLargoDoor.Y), y)
	require.Equal(t, scenery.DoorOpen, f.door(keyLargoDoor.X, keyLargoDoor.Y, at))
	done := at.Add(game.StepInterval + doorHold + doorFrame)
	require.Equal(t, scenery.DoorShut, f.door(keyLargoDoor.X, keyLargoDoor.Y, done), "the door shuts behind the rider")
	require.LessOrEqual(t, done.Sub(now), 300*time.Millisecond)

	_, ok = f.arrive(actor{Avatar: protocol.Avatar{Pos: game.Pos{Map: keyLargo, X: 20, Y: 20}}}, -1, at, now)
	require.False(t, ok, "riders appearing away from doors just appear")
}

func TestRemoteRiderLeavingWalksIntoTheDoor(t *testing.T) {
	f := shownEffects(keyLargo)
	now := time.Now()
	r := remoteActor{actor: actor{Avatar: protocol.Avatar{ID: 9, Pos: keyLargoStep, Dir: 3}}, target: keyLargoStep}
	require.True(t, f.depart(9, r, now))
	require.Equal(t, scenery.DoorOpen, f.door(keyLargoDoor.X, keyLargoDoor.Y, now))
	f.advance(now.Add(game.StepInterval / 2))
	require.Equal(t, keyLargoDoor, f.ghosts[0].rider.Pos)
	f.advance(now.Add(game.StepInterval))
	require.Zero(t, f.ghosts[0].id, "the ghost is gone once through the door")

	away := remoteActor{actor: actor{Avatar: protocol.Avatar{ID: 3, Pos: game.Pos{Map: keyLargo, X: 20, Y: 20}}}, target: game.Pos{Map: keyLargo, X: 20, Y: 20}}
	require.False(t, f.depart(3, away, now), "riders leaving away from doors just vanish")
	for i := range maxGhosts + 2 {
		f.depart(int64(i+1), r, now.Add(time.Duration(i)*time.Millisecond))
	}
	require.Len(t, f.ghosts, maxGhosts)
}

func TestSnowfallIsBoundedAndWraps(t *testing.T) {
	s := snowfall{}
	now := time.Now()
	s.update(now, 32, 32)
	require.Equal(t, minFlakes, s.n)
	s.update(now, 4000, 4000)
	require.Equal(t, maxFlakes, s.n)
	s.update(now, 390/2, 844/2)
	require.GreaterOrEqual(t, s.n, minFlakes)
	require.LessOrEqual(t, s.n, maxFlakes)
	before := s.flakes[0].y
	s.update(now.Add(time.Hour), 195, 422)
	require.InDelta(t, s.flakes[0].speed*snowMaxStep.Seconds(), s.flakes[0].y-before, 1e-9, "a long pause is not a jump")
	for _, cam := range [][2]int{{0, 0}, {-500, 7000}, {123456, -98765}} {
		for i := range s.n {
			x, y := s.at(i, cam[0], cam[1], 195, 422)
			require.True(t, x >= 0 && x < 195 && y >= 0 && y < 422, "flake %d at %d,%d", i, x, y)
		}
	}
	require.True(t, snowy(game.World[13]))
	require.False(t, snowy(game.World[keyLargo]))
	for id, m := range game.World {
		if !m.Outdoors() {
			require.False(t, snowy(m), "no snow indoors on map %d", id)
		}
	}
}

func TestNPCFacesTheRiderTalkingToIt(t *testing.T) {
	npc := game.Pos{Map: 1, X: 5, Y: 5}
	require.Equal(t, 3, facing(npc, game.Pos{Map: 1, X: 5, Y: 4}, 0))
	require.Equal(t, 1, facing(npc, game.Pos{Map: 1, X: 4, Y: 5}, 0))
	require.Equal(t, 2, facing(npc, game.Pos{Map: 1, X: 6, Y: 5}, 0))
	require.Equal(t, 0, facing(npc, game.Pos{Map: 1, X: 5, Y: 6}, 0))
	require.Equal(t, 0, facing(npc, game.Pos{Map: 1, X: 7, Y: 5}, 0), "a rider who has walked away is not watched")
	require.Equal(t, 0, facing(npc, game.Pos{Map: 2, X: 5, Y: 4}, 0))
}

func TestAmbientFramesStayInRange(t *testing.T) {
	now := time.Now()
	leaning, resting := 0, 0
	for i := range 200 {
		at := now.Add(time.Duration(i) * 37 * time.Millisecond)
		require.Contains(t, []int{0, 1}, swayFrame(at, 48, 96))
		f := foamFrame(at, i*16, 32)
		require.True(t, f >= 0 && f < scenery.ShoreFrames)
		switch r := rippleFrame(at, 64, i); {
		case r < 0:
			resting++
		default:
			require.Less(t, r, scenery.ShoreFrames)
		}
		if swayFrame(at, i*16, 0) == 1 {
			leaning++
		}
	}
	require.Positive(t, resting)
	require.Positive(t, leaning)
	require.Less(t, leaning, 100, "plants lean only now and then")
}
