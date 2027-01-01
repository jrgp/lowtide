package game

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEffectivenessAndDamage(t *testing.T) {
	want := [4][4]int{{50, 50, 200, 100}, {200, 50, 50, 100}, {50, 200, 50, 100}, {100, 100, 100, 100}}
	for attack := range want {
		assert.Equal(t, want[attack][:], Effect[attack][:4])
	}
	attacker, defender := createMonster(1, 0, 5), createMonster(2, 2, 5)
	mv := Moves[2]
	assert.Equal(t, 32, Damage(attacker, defender, mv, 100, false), "super-effective damage")
	assert.Equal(t, 48, Damage(attacker, defender, mv, 100, true), "critical damage")
	assert.Equal(t, 27, Damage(attacker, defender, mv, 85, false), "minimum damage roll")
}

func TestExperienceAndPP(t *testing.T) {
	m := createMonster(1, 0, 6)
	m.PP[0] = 1
	m.HP -= 5
	assert.True(t, m.Earn(m.NextXP()+1))
	assert.Equal(t, 7, m.Level)
	assert.Equal(t, 1, m.XP)
	assert.Equal(t, m.MaxHP()-5, m.HP)
	assert.Equal(t, 1, m.PP[0], "existing move retains its uses")
	assert.Equal(t, Moves[1].PP, m.PP[2], "new move starts with full uses")
	assert.True(t, m.Earn(10_000_000))
	assert.Greater(t, m.Level, MaxLevel, "riders' monsters keep leveling past the campaign")
	level := m.Level
	assert.True(t, m.Earn(m.NextXP()-m.XP))
	assert.Equal(t, level+1, m.Level)
	assert.Zero(t, m.XP)
}

func TestCaptureChance(t *testing.T) {
	m := createMonster(0, 9, 3)
	full := CaptureChance(m, Items[0])
	assert.Equal(t, 22, full)
	assert.Equal(t, 33, CaptureChance(m, Items[1]))
	m.HP = 36
	assert.Equal(t, 25, CaptureChance(m, Items[0]))
	assert.Equal(t, 38, CaptureChance(m, Items[1]), "boost applies to the fractional chance, before rounding")
	m.HP = 1
	weak := CaptureChance(m, Items[0])
	strong := CaptureChance(m, Items[1])
	assert.Greater(t, weak, full)
	assert.Equal(t, 95, strong)
	assert.Equal(t, 5, CaptureChance(m, Item{Catch: 1}), "minimum capture chance")
}

func TestCaptureConsumesItemAndStoresOverflow(t *testing.T) {
	p := NewPlayer()
	p.Bag[1] = 3
	p.NextID = 7
	p.Pos.Map = 14
	for i := range PartyMax {
		p.Party = append(p.Party, createMonster(i+1, 0, 5))
	}
	p.startBattle("Wild Pogo", true, -1, Trainer{Team: []int{9}, Level: 3})
	enemy := p.Battle.Foes[0]
	enemy.HP = 1
	_, ok := p.throwSnare(enemy, 1, 99)
	require.False(t, ok)
	assert.Equal(t, 2, p.Bag[1])
	assert.NotNil(t, p.Battle)
	assert.Equal(t, 7, p.NextID)
	res, ok := p.throwSnare(enemy, 1, 0)
	require.True(t, ok)
	assert.Equal(t, 1, p.Bag[1])
	assert.Nil(t, p.Battle)
	assert.Len(t, p.Party, PartyMax)
	assert.Equal(t, "Caught Pogo! Your Party is full, so it went to Storage.", res.Text)
	require.Len(t, p.Storage, 1)
	assert.Equal(t, 7, p.Storage[0].ID)
	assert.Equal(t, 9, p.Storage[0].Species)
	assert.Equal(t, 1, p.Storage[0].HP)
	assert.Equal(t, Origin{Kind: OriginCaught, Map: 14}, p.Storage[0].Origin, "it remembers the road it was caught on")
}

func TestMapConnectivityAndCollision(t *testing.T) {
	_, ok := Step(Start, 17)
	assert.False(t, ok, "invalid direction")
	_, ok = Step(Pos{0, 18, 10}, East)
	assert.False(t, ok, "NPC collision")
	clinic := RoomOf(0, "clinic")
	_, ok = Step(World[clinic].ServiceFront(clinic, World[clinic].NPCs[0]), North)
	assert.False(t, ok, "counter collision")
	_, ok = Step(Pos{1, 15, 20}, 0)
	assert.False(t, ok, "deep water collision")
	got, ok := Step(Pos{0, 30, 12}, 2)
	assert.True(t, ok, "east exit is passable")
	assert.Equal(t, Pos{14, 1, 12}, got)
	got, ok = Step(Pos{0, 20, 1}, North)
	assert.True(t, ok, "north exit is passable")
	assert.Equal(t, Pos{15, 15, 30}, got, "the offset along the road is kept")
	got, ok = Step(Pos{15, 16, 30}, South)
	assert.True(t, ok, "south exit is passable")
	assert.Equal(t, Pos{0, 21, 1}, got)
	queue := []Pos{Start}
	seen := map[Pos]bool{Start: true}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		for i := range DX {
			to, ok := Step(p, i)
			if ok && !seen[to] {
				seen[to] = true
				queue = append(queue, to)
			}
		}
	}
	for id, m := range World {
		for _, n := range m.NPCs {
			canTalk := false
			for p := range seen {
				for dir := range DX {
					canTalk = canTalk || p.Map == id && m.Reaches(p.X, p.Y, dir, n)
				}
			}
			assert.True(t, canTalk, "%s in %s is unreachable", n.Name, m.Name)
		}
	}
}

func TestInventoryAndPartyOwnership(t *testing.T) {
	now := time.Now()
	p := NewPlayer()
	_, err := p.Act(ActStarter, 0, 0, now)
	require.NoError(t, err)
	require.Len(t, p.Party, 1)
	assert.Equal(t, Origin{Kind: OriginStarter, Map: Start.Map}, p.Party[0].Origin, "the starter remembers where it was chosen")
	_, err = p.Act(ActBuy, 0, 0, now)
	assert.Error(t, err, "purchase outside shop")
	p.Pos = Pos{0, 14, 10}
	p.Dir = North
	_, err = p.Act(ActBuy, 0, 0, now)
	assert.Error(t, err, "purchase at the shop door")
	shop := RoomOf(0, "shop")
	p.Pos = World[shop].ServiceFront(shop, World[shop].NPCs[0])
	bought, err := p.Act(ActBuy, 0, 0, now)
	require.NoError(t, err)
	assert.Equal(t, "money", bought.Sound, "a purchase sounds the till, not a menu tick as well")
	assert.Equal(t, 110, p.Money)
	assert.Equal(t, 2, p.Bag[0])
	p.Party[0].HP--
	_, err = p.Act(ActUse, 123, 0, now)
	assert.Error(t, err, "tonic on an invalid monster")
	assert.Equal(t, 3, p.Bag[2])
	_, err = p.Act(ActUse, p.Party[0].ID, 0, now)
	require.NoError(t, err)
	assert.Equal(t, 2, p.Bag[2])
	assert.Equal(t, p.Party[0].MaxHP(), p.Party[0].HP)
	_, err = p.Act(ActDeposit, p.Party[0].ID, 0, now)
	assert.EqualError(t, err, "Keep a conscious monster in your Party and room in Storage.", "moving the last monster to Storage")
	p.Party = append(p.Party, createMonster(2, 1, 5))
	res, err := p.Act(ActDeposit, 2, 0, now)
	require.NoError(t, err)
	assert.Equal(t, "Moved "+Dex[1].Name+" to Storage.", res.Text)
	require.Len(t, p.Storage, 1)
	_, err = p.Act(ActLead, 2, 0, now)
	assert.EqualError(t, err, "That monster isn't in your Party.", "a monster in Storage cannot lead")
	res, err = p.Act(ActWithdraw, 2, 0, now)
	require.NoError(t, err)
	assert.Equal(t, "Added "+Dex[1].Name+" to your Party.", res.Text)
	assert.Len(t, p.Party, 2)
	assert.Empty(t, p.Storage)
	res, err = p.Act(ActLead, 2, 0, now)
	require.NoError(t, err)
	assert.Equal(t, Dex[1].Name+" now leads your Party.", res.Text)
	_, err = p.Act(ActWithdraw, 2, 0, now)
	assert.EqualError(t, err, "That monster isn't in Storage.")
	p.Storage = []Monster{createMonster(3, 2, 5)}
	for len(p.Party) < PartyMax {
		p.Party = append(p.Party, createMonster(10+len(p.Party), 0, 5))
	}
	_, err = p.Act(ActWithdraw, 3, 0, now)
	assert.EqualError(t, err, "Your Party is full. Move a monster to Storage first.")
}

func TestBattleTurnsBadgesAndRecovery(t *testing.T) {
	now := time.Now()
	p := NewPlayer()
	_, err := p.Act(ActStarter, 2, 0, now)
	require.NoError(t, err)
	require.Len(t, p.Party, 1)
	p.Party[0] = createMonster(1, 2, 30)
	p.Pos = Pos{7, 8, 5}
	accept(t, &p, now)

	turn := p.Turn
	for _, bad := range []struct{ op, arg, turn int }{{ActAttack, 1, turn - 1}, {ActSwitch, 99, turn}, {ActItem, 0, turn}, {ActFlee, 0, turn}, {ActMove, 2, turn}} {
		_, err := p.Act(bad.op, bad.arg, bad.turn, now)
		require.Error(t, err, "invalid action: %+v", bad)
		require.Equal(t, turn, p.Turn, "invalid action: %+v", bad)
	}
	for i := 0; i < 8 && p.Battle != nil; i++ {
		_, err := p.Act(ActAttack, 1, p.Turn, now)
		require.NoError(t, err)
	}
	require.Nil(t, p.Battle)
	assert.True(t, p.Badges[0])
	assert.Equal(t, 350, p.Money)
	p.Party[0].HP = 1
	p.startBattle("Wild Wick", true, -1, Trainer{Team: []int{4}, Level: 50})
	for i := 0; i < 15 && p.Battle != nil; i++ {
		result, err := p.Act(ActAttack, 0, p.Turn, now)
		require.NoError(t, err)
		if p.Battle == nil {
			assert.Equal(t, OutcomeDefeat, result.Outcome)
		}
	}
	assert.Equal(t, Clinic(), p.Pos, "riders who never healed are brought to the Del Mar clinic")
	assert.Equal(t, North, p.Dir, "facing the nurse")
	assert.Equal(t, p.Party[0].MaxHP(), p.Party[0].HP)
}

// A wipe returns the player to the nurse who last healed them, not to Del Mar.
func TestDefeatReturnsToLastNurse(t *testing.T) {
	p := NewPlayer()
	p.Party = []Monster{createMonster(1, 0, 5)}
	now := time.Now()
	clinic := RoomOf(2, "clinic")
	nurse := World[clinic].ServiceFront(clinic, World[clinic].NPCs[0])
	p.Enter(nurse)
	p.Dir = 3
	result, err := p.Act(ActTalk, 0, 0, now)
	require.NoError(t, err)
	require.Equal(t, World[clinic].NPCs[0].Text, result.Text)
	require.Contains(t, result.Text, "Your party and moves are fully restored.")
	assert.Equal(t, "heal", result.Sound)

	p.Enter(Pos{Map: 3, X: 1, Y: 12})
	p.Dir = 2
	p.Party[0].HP = 1
	p.startBattle("Wild Wick", true, -1, Trainer{Team: []int{4}, Level: 50})
	for i := 0; i < 15 && p.Battle != nil; i++ {
		result, err = p.Act(ActAttack, 0, p.Turn, now)
		require.NoError(t, err)
	}
	require.Nil(t, p.Battle)
	assert.Equal(t, OutcomeDefeat, result.Outcome)
	assert.Equal(t, nurse, p.Pos)
	assert.Equal(t, 3, p.Dir, "facing the nurse")
	assert.Equal(t, "You woke up in the Key Largo Clinic. Nurse Coral healed your party.", result.Text)
	assert.Equal(t, p.Party[0].MaxHP(), p.Party[0].HP)
	_, npc := p.neighbor(World[p.Pos.Map], "heal")
	assert.NotNil(t, npc, "the nurse is right there")
}

func TestAllGymsAwardDistinctBadges(t *testing.T) {
	p := NewPlayer()
	for id, species := range []int{1, 43, 50, 51, 53, 56} {
		p.Party = append(p.Party, createMonster(id+1, species, MaxLevel))
	}
	now := time.Now()
	for _, id := range []int{7, 8, 9, 22, 23, 24, 25} {
		p.Pos = Pos{Map: id, X: 8, Y: 5}
		accept(t, &p, now)
		var result Result
		for p.Battle != nil {
			for i := range p.Battle.Foes {
				p.Battle.Foes[i].HP = 1
			}
			var err error
			result, err = p.Act(ActAttack, 0, p.Turn, now)
			require.NoError(t, err)
		}
		assert.True(t, p.Badges[Trainers[id][1].Badge-1], "%s awarded no badge", World[id].Name)
		assert.Equal(t, "badge", result.Sound, "%s's badge has its fanfare", World[id].Name)
		p.heal()
	}
	p.Pos = Pos{Map: 7, X: 8, Y: 5}
	accept(t, &p, now)
	for p.Battle != nil {
		for i := range p.Battle.Foes {
			p.Battle.Foes[i].HP = 1
		}
		result, err := p.Act(ActAttack, 0, p.Turn, now)
		require.NoError(t, err)
		if p.Battle == nil {
			assert.Equal(t, "victory", result.Sound, "a rematch awards no badge, so no fanfare")
		}
	}
	p.Pos = Pos{Map: 25, X: 8, Y: 5}
	accept(t, &p, now)
	assert.True(t, p.Battle.Rematch, "completed campaign unlocks leader rematches")
	assert.True(t, p.Badges[6], "rematches do not remove or re-award badges")
}

func TestGymLeaderTeamsAndProgression(t *testing.T) {
	tests := []struct {
		mapID, badge, level int
		name                string
		team                []int
	}{
		{7, 1, 8, "Captain Rio", []int{30, 6}},
		{8, 2, 12, "Gardener Lee", []int{7, 29}},
		{9, 3, 16, "Chief Ash", []int{3, 45, 0}},
		{22, 4, 24, "Riley Crane", []int{50, 58, 70}},
		{23, 5, 30, "Rafe Calder", []int{55, 71, 43}},
		{24, 6, 36, "Dr. Ines Solis", []int{53, 57, 73}},
		{25, 7, 42, "Mara North", []int{52, 56, 72}},
	}
	seenLeaders := map[string]bool{}
	seenLooks := map[int]bool{}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			leader := World[test.mapID].NPCs[1]
			trainer := Trainers[test.mapID][1]
			assert.Equal(t, "trainer", leader.Role)
			assert.Equal(t, test.name, leader.Name)
			assert.Equal(t, test.badge, trainer.Badge)
			assert.Equal(t, test.level, trainer.Level)
			assert.Equal(t, test.team, trainer.Team)
			assert.False(t, seenLeaders[leader.Name], "leader names are unique")
			assert.False(t, seenLooks[leader.Look], "leader appearances are unique")
			seenLeaders[leader.Name] = true
			seenLooks[leader.Look] = true
		})
	}
	require.Len(t, seenLeaders, 7)
	require.Len(t, seenLooks, 7)
	assert.Equal(t, []string{"Water", "Grass", "Fire", "Electric", "Flying", "Poison", "Ice"}, BadgeNames[:])
}

func TestThreeBadgePlayerCanChallengeNewGyms(t *testing.T) {
	p := NewPlayer()
	p.Party = []Monster{createMonster(1, 1, MaxLevel)}
	p.Badges[0], p.Badges[1], p.Badges[2] = true, true, true
	p.Pos = Pos{Map: 22, X: 8, Y: 5}
	accept(t, &p, time.Now())
	assert.Equal(t, 4, p.Battle.Badge)
	assert.False(t, p.Badges[3], "new badge is awarded only after winning")
}

func TestGymRematchesRequireCampaignAndUseTheGymsElement(t *testing.T) {
	tests := []struct {
		mapID, level, badge int
		element             Element
	}{
		{7, 45, 1, Water},
		{8, 47, 2, Grass},
		{9, 49, 3, Fire},
		{22, 51, 4, Electric},
		{23, 53, 5, Flying},
		{24, 55, 6, Poison},
		{25, 57, 7, Ice},
	}
	now := time.Now()
	for _, test := range tests {
		t.Run(World[test.mapID].Name, func(t *testing.T) {
			p := NewPlayer()
			p.ID = 42
			rematch := GymRematches[test.mapID].Rematch(p.ID, 0)
			require.Len(t, rematch.Team, 6)
			assert.Equal(t, test.badge, rematch.Badge)
			assert.Equal(t, test.element, GymElement(test.badge))
			for i, species := range rematch.Team {
				assert.Equal(t, test.element, Dex[species].Type, "team slot %d", i)
				assert.NotEmpty(t, RematchMoves(species, rematch.Level+i), "team slot %d", i)
			}

			p.Party = []Monster{createMonster(1, 9, MaxLevel)}
			p.Pos = Pos{Map: test.mapID, X: 8, Y: 5}
			for i := range p.Badges {
				p.Badges[i] = true
			}
			missingBadge := 6
			if test.badge == 7 {
				missingBadge = 0
			}
			p.Badges[missingBadge] = false
			talk, err := p.Act(ActTalk, 0, 0, now)
			require.NoError(t, err)
			require.NotNil(t, talk.Offer)
			assert.Contains(t, talk.Offer.Reason, "Rematches unlock")
			assert.Contains(t, talk.Text, "Gym record: 0W–0L")
			assert.Zero(t, talk.Offer.Monsters, "an unavailable battle shows no team")
			_, err = p.Act(ActBattle, talk.Offer.Arg(), p.Turn, now)
			var speech Speech
			require.ErrorAs(t, err, &speech, "an unavailable rematch can't be accepted")
			assert.Contains(t, speech.Text, "Rematches unlock")
			assert.Nil(t, p.Battle)

			p.Badges[missingBadge] = true
			talk, err = p.Act(ActTalk, 0, 0, now)
			require.NoError(t, err)
			require.NotNil(t, talk.Offer)
			assert.Equal(t, BattleOffer{Map: test.mapID, NPC: 1, Name: World[test.mapID].NPCs[1].Name,
				Role: BadgeNames[test.badge-1] + " Gym Leader", Greeting: rematch.Greeting,
				Monsters: 6, MinLevel: test.level, MaxLevel: test.level + 5, Rematch: true}, *talk.Offer)
			result := accept(t, &p, now)
			assert.True(t, p.Battle.Rematch)
			assert.Equal(t, test.badge, p.Battle.Badge)
			assert.Equal(t, rematch.Prize, p.Battle.Prize)
			require.Len(t, p.Battle.Foes, 6)
			for i, foe := range p.Battle.Foes {
				assert.Equal(t, rematch.Team[i], foe.Species)
				assert.Equal(t, test.level+i, foe.Level)
				assert.Equal(t, RematchMoves(foe.Species, foe.Level), foe.Moves())
			}
			assert.Contains(t, result.Text, "Gym record: 0W–0L (0.0%)")
			assert.Empty(t, p.GymRecords[test.badge-1].Recent, "starting a rematch is not a result")
		})
	}
}

func TestGymRecordStreaksAndRecentHistory(t *testing.T) {
	p := NewPlayer()
	battle := &Battle{Badge: 1}
	for range 8 {
		p.recordGymBattle(battle, true)
	}
	p.recordGymBattle(battle, false)
	for range 3 {
		p.recordGymBattle(battle, true)
	}
	record := p.GymRecords[0]
	assert.Equal(t, 11, record.Wins)
	assert.Equal(t, 1, record.Losses)
	assert.Equal(t, 3, record.CurrentStreak)
	assert.Equal(t, 8, record.LongestStreak)
	assert.Equal(t, []string{"W", "W", "W", "L", "W", "W", "W", "W", "W", "W"}, record.Recent)
	assert.Contains(t, record.summary(), "11W–1L (91.7%)")
}

func TestGymRematchesCanBeRepeatedWithoutCooldown(t *testing.T) {
	now := time.Now()
	p := NewPlayer()
	p.Party = make([]Monster, PartyMax)
	for i := range p.Party {
		p.Party[i] = createMonster(i+1, 9, MaxLevel)
		p.Party[i].Learned = [4]int{1, 1, 1, 1}
		p.Party[i].PP = [4]int{Moves[0].PP, Moves[0].PP, Moves[0].PP, Moves[0].PP}
		p.Party[i].Combat.Speed = 1_000
	}
	p.Badges = [7]bool{true, true, true, true, true, true, true}
	p.Pos = Pos{Map: 7, X: 8, Y: 5}

	for attempt := 0; attempt < 2; attempt++ {
		result := accept(t, &p, now)
		assert.True(t, p.Battle.Rematch, "attempt %d", attempt+1)
		expected := GymRematches[7].Rematch(p.ID, attempt)
		for i, foe := range p.Battle.Foes {
			assert.Equal(t, expected.Team[i], foe.Species, "attempt %d", attempt+1)
			assert.Equal(t, expected.Level+i, foe.Level, "attempt %d", attempt+1)
		}
		if attempt == 1 {
			assert.Contains(t, result.Text, "Gym record: 1W–0L")
		}
		var victory Result
		var err error
		for p.Battle != nil {
			if p.Party[p.Battle.Active].HP == 0 {
				replacement := p.firstHealthy(p.Battle.Active)
				require.GreaterOrEqual(t, replacement, 0)
				_, err = p.Act(ActSwitch, p.Party[replacement].ID, p.Turn, now)
				require.NoError(t, err)
				continue
			}
			p.Battle.Foes[p.Battle.Enemy].HP = 1
			victory, err = p.Act(ActAttack, 0, p.Turn, now)
			require.NoError(t, err)
		}
		assert.NotContains(t, victory.Text, "earned the Water badge")
	}
	assert.Equal(t, 2, p.GymRecords[0].Wins)
	assert.Equal(t, map[int]int{GymRematches[7].ID: 2}, p.TrainerWins, "each rematch victory counts once")
	assert.Equal(t, []string{"W", "W"}, p.GymRecords[0].Recent)
	assert.True(t, p.Badges[0], "rematches keep the earned badge")
	assert.Equal(t, 140+2*GymRematches[7].Prize, p.Money, "both rematches award their normal prize")
}

func TestGymBattleLossIsRecordedOnlyAtTerminalResult(t *testing.T) {
	now := time.Now()
	p := NewPlayer()
	p.Party = []Monster{createMonster(1, 0, 1)}
	p.Party[0].HP = 1
	p.Party[0].PP = [4]int{}
	p.Pos = Pos{Map: 7, X: 8, Y: 5}
	accept(t, &p, now)
	assert.Zero(t, p.GymRecords[0].Losses, "an ongoing battle is not recorded")

	foe := NewRematchMonster(9, 62)
	foe.Learned, foe.PP = [4]int{1, 1, 1, 1}, [4]int{25, 25, 25, 25}
	foe.HP = foe.MaxHP()
	foe.Combat.Speed = 1_000
	p.Battle.Foes[0] = foe
	result, err := p.Act(ActAttack, 4, p.Turn, now)
	require.NoError(t, err)
	require.Nil(t, p.Battle)
	assert.Equal(t, OutcomeDefeat, result.Outcome)
	assert.Equal(t, 1, p.GymRecords[0].Losses)
	assert.Equal(t, []string{"L"}, p.GymRecords[0].Recent)
	assert.False(t, p.Badges[0], "losing the first challenge does not award its badge")

	_, err = p.Act(ActAttack, 4, p.Turn, now)
	assert.Error(t, err, "a completed battle cannot be settled a second time")
	assert.Equal(t, 1, p.GymRecords[0].Losses)
}

func TestResolvedBattleBeats(t *testing.T) {
	now := time.Now()
	p := NewPlayer()
	p.Party = []Monster{createMonster(1, 0, 7)}
	p.startBattle("Wild Pogo", true, -1, Trainer{Team: []int{9}, Level: 2})
	p.Battle.Foes[0].HP = 1
	p.Party[0].XP = p.Party[0].NextXP() - 1
	result, err := p.Act(ActAttack, 0, p.Turn, now)
	require.NoError(t, err)
	require.Nil(t, p.Battle)
	require.Len(t, result.Beats, 3)
	assert.Equal(t, BeatStrike, result.Beats[0].Kind)
	assert.Equal(t, 1, result.Beats[0].Side)
	assert.Equal(t, p.Party[0].Moves()[0]+1, result.Beats[0].Move, "the client plays the move's sound")
	assert.Zero(t, result.Beats[0].Monster.HP)
	assert.Equal(t, BeatFaint, result.Beats[1].Kind)
	assert.Equal(t, BeatXP, result.Beats[2].Kind)
	assert.Equal(t, 30, result.Beats[2].Value)
	assert.Equal(t, p.Party[0], result.Beats[2].Monster)
	assert.Contains(t, result.Beats[2].Detail, "level 8")
	assert.Equal(t, "Victory! +$14. "+Dex[0].Name+" gained 30 XP and reached level 8!", result.Text,
		"the prize, XP and level-up are summed up in one message")
}

func TestEscapingEndsTheBattleAtOnce(t *testing.T) {
	p := NewPlayer()
	p.Party = []Monster{createMonster(1, 0, 7)}
	p.startBattle("Wild Pogo", true, -1, Trainer{Team: []int{9}, Level: 2})
	result, err := p.Act(ActFlee, 0, p.Turn, time.Now())
	require.NoError(t, err)
	assert.Nil(t, p.Battle)
	assert.Equal(t, OutcomeEscape, result.Outcome)
	assert.Equal(t, "Got away safely!", result.Text)
	assert.Empty(t, result.Beats)
}

// Every conscious party monster that damaged a foe shares its XP; others get none.
func TestXPIsSharedBetweenMonstersThatDamagedTheFoe(t *testing.T) {
	now := time.Now()
	p := NewPlayer()
	// Bench monsters: 2 helps then faints, 3 helps and stays conscious, 4 never fights.
	p.Party = []Monster{createMonster(1, 0, 20), createMonster(2, 1, 20), createMonster(3, 2, 20), createMonster(4, 0, 20)}
	p.startBattle("Wild Pogo", true, -1, Trainer{Team: []int{9, 9}, Level: 30})
	foe := &p.Battle.Foes[0]
	foe.HP = foe.MaxHP()
	attack := func(slot int) Result {
		t.Helper()
		for {
			// The strong foe may knock out the attacker; keep it fighting.
			p.Party[p.Battle.Active].HP = p.Party[p.Battle.Active].MaxHP()
			before := foe.HP
			res, err := p.Act(ActAttack, 0, p.Turn, now)
			require.NoError(t, err)
			if foe.HP < before || foe.HP == 0 {
				return res
			}
		}
	}
	for _, i := range []int{1, 2} {
		p.Party[p.Battle.Active].HP = p.Party[p.Battle.Active].MaxHP()
		_, err := p.Act(ActSwitch, p.Party[i].ID, p.Turn, now)
		require.NoError(t, err)
		require.Equal(t, i, p.Battle.Active)
		attack(0)
		require.Positive(t, foe.HP, "the foe must survive the helpers")
	}
	assert.ElementsMatch(t, []int{2, 3}, p.Battle.Hitters)
	p.Party[2].HP = p.Party[2].MaxHP()
	_, err := p.Act(ActSwitch, p.Party[0].ID, p.Turn, now)
	p.Party[1].HP = 0
	require.NoError(t, err)
	before := [4]int{}
	for i, m := range p.Party {
		before[i] = m.Level*1000 + m.XP
	}
	foe.HP = 1
	res := attack(0)
	var earned []int
	for _, b := range res.Beats {
		if b.Kind == BeatXP {
			earned = append(earned, b.Monster.ID)
			assert.Equal(t, (14+30*8+1)/2, b.Value, "two earners split the XP, rounding up")
		}
	}
	assert.Equal(t, []int{1, 3}, earned, "the active monster first, then conscious helpers")
	assert.Greater(t, p.Party[0].Level*1000+p.Party[0].XP, before[0])
	assert.Equal(t, before[1], p.Party[1].Level*1000+p.Party[1].XP, "fainted helpers earn nothing")
	assert.Greater(t, p.Party[2].Level*1000+p.Party[2].XP, before[2])
	assert.Equal(t, before[3], p.Party[3].Level*1000+p.Party[3].XP, "monsters that never hit earn nothing")
	require.NotNil(t, p.Battle, "a second foe follows")
	assert.Empty(t, p.Battle.Hitters, "the next foe starts a fresh tally")
}

func TestDuelBeatsUseEachRidersPerspective(t *testing.T) {
	a := []Monster{createMonster(1, 0, 8)}
	b := []Monster{createMonster(1, 2, 5)}
	d := NewDuel(a, b, .5)
	d.Parties[1][0].HP = 1
	winner, updated, err := d.Choose(0, ActAttack, 0)
	require.NoError(t, err)
	assert.Equal(t, -1, winner)
	assert.False(t, updated)
	assert.Empty(t, d.Beats(0))
	winner, updated, err = d.Choose(1, ActAttack, 0)
	require.NoError(t, err)
	assert.Equal(t, 0, winner)
	assert.True(t, updated)
	for side := range 2 {
		beats := d.Beats(side)
		require.Len(t, beats, 2)
		assert.Equal(t, BeatStrike, beats[0].Kind)
		assert.Equal(t, a[0].Moves()[0]+1, beats[0].Move, "both riders hear the move, as in a wild battle")
		assert.Equal(t, BeatFaint, beats[1].Kind)
		assert.Equal(t, 1-side, beats[0].Side)
		assert.Equal(t, 1-side, beats[1].Side)
	}

	assert.Equal(t, a[0].MaxHP(), a[0].HP)
	assert.Equal(t, b[0].MaxHP(), b[0].HP)
}

func TestDuelRequiresReplacementBeforeNextTurn(t *testing.T) {
	a := createMonster(1, 0, 20)
	lead, backup := createMonster(2, 2, 5), createMonster(3, 1, 5)
	lead.HP = 1
	// Force a guaranteed hit on a slower foe.
	a.Learned[0] = 1
	d := NewDuel([]Monster{a}, []Monster{lead, backup}, .5)
	_, updated, err := d.Choose(0, ActAttack, 0)
	require.NoError(t, err)
	require.False(t, updated)
	winner, updated, err := d.Choose(1, ActAttack, 0)
	require.NoError(t, err)
	assert.Equal(t, -1, winner)
	assert.True(t, updated)
	require.Zero(t, d.Parties[1][0].HP)
	assert.True(t, d.Waiting(0))
	assert.Equal(t, 0, d.TimedOut())
	_, _, err = d.Choose(1, ActAttack, 0)
	require.Error(t, err)
	_, updated, err = d.Choose(1, ActSwitch, backup.ID)
	require.NoError(t, err)
	assert.True(t, updated)
	assert.Equal(t, 1, d.Active[1])
	assert.False(t, d.Waiting(0))
	assert.Equal(t, -1, d.TimedOut())
}

// Every NPC's line, or refusal, names that NPC; signs and system messages have no NPC.
func TestTalkingNamesTheSpeaker(t *testing.T) {
	now := time.Now()
	// facing stands the rider where they talk to whoever is at x, y: below them, or across the
	// counter from a nurse or clerk.
	facing := func(p *Player, x, y int) {
		p.Pos, p.Dir = World[p.Pos.Map].ServiceFront(p.Pos.Map, NPC{X: x, Y: y}), North
	}
	talked := map[string]bool{}
	for id, m := range World {
		for i, npc := range m.NPCs {
			p := NewPlayer()
			p.Party = []Monster{createMonster(1, 9, MaxLevel)}
			p.Pos.Map = id
			facing(&p, npc.X, npc.Y)
			result, err := p.Act(ActTalk, 0, 0, now)
			require.NoError(t, err, "%s in %s", npc.Name, m.Name)
			assert.Equal(t, npc.Name, result.Speaker, "%s in %s", npc.Name, m.Name)
			want := npc.Text
			if npc.Role == "trainer" {
				want = Trainers[id][i].Greeting
				require.NotNil(t, result.Offer, "%s in %s", npc.Name, m.Name)
				assert.Nil(t, p.Battle, "talking to %s starts no battle", npc.Name)
			} else {
				assert.Nil(t, result.Offer, "%s offers no battle", npc.Name)
			}
			assert.Equal(t, want, result.Text, "the line is the NPC's own, without a name prefix")
			talked[npc.Role] = true
		}
	}
	assert.Equal(t, map[string]bool{"heal": true, "shop": true, "guide": true, "trainer": true, "local": true}, talked)

	// A gym leader whose badge the rider has, and a trainer resting after a battle, say so.
	p := NewPlayer()
	p.Party = []Monster{createMonster(1, 9, MaxLevel)}
	leader := World[8].NPCs[1]
	p.Pos.Map = 8
	facing(&p, leader.X, leader.Y)
	p.Badges[1] = true
	refusal, err := p.Act(ActTalk, 0, 0, now)
	require.NoError(t, err)
	require.NotNil(t, refusal.Offer)
	assert.Equal(t, "Gardener Lee", refusal.Speaker)
	assert.Contains(t, refusal.Text, "Rematches unlock after completing the gym campaign.")
	assert.Contains(t, refusal.Text, "Gym record:")
	assert.Equal(t, refusal.Text, refusal.Offer.Reason)

	route := slices.IndexFunc(World, func(m Map) bool { return len(m.NPCs) == 1 && m.NPCs[0].Role == "trainer" })
	trainer := World[route].NPCs[0]
	p.Pos.Map = route
	facing(&p, trainer.X, trainer.Y)
	offer, err := p.Act(ActTalk, 0, 0, now)
	require.NoError(t, err)
	require.NotNil(t, offer.Offer)
	assert.Equal(t, trainer.Name, offer.Speaker)
	assert.Equal(t, Trainers[route][0].Greeting, offer.Text)

	// Reading a sign is headed "Sign"; a purchase is a system message with no speaker.
	signs := 0
	for id, m := range World {
		for i, tile := range m.Tiles {
			if tile == SignTile {
				p.Pos.Map = id
				facing(&p, i%m.W, i/m.W)
				result, err := p.Act(ActTalk, 0, 0, now)
				require.NoError(t, err)
				assert.Equal(t, SignSpeaker, result.Speaker)
				assert.True(t, strings.HasPrefix(result.Text, m.Name+" — "), result.Text)
				signs++
			}
		}
	}
	assert.Positive(t, signs)
	shop := RoomOf(2, "shop")
	clerk := World[shop].NPCs[0]
	require.Equal(t, "shop", clerk.Role)
	p.Pos.Map, p.Money = shop, 100
	facing(&p, clerk.X, clerk.Y)
	result, err := p.Act(ActBuy, 0, 0, now)
	require.NoError(t, err)
	assert.Empty(t, result.Speaker)
	assert.Equal(t, "Bought Snare.", result.Text)
}

// TestEveryServiceWorksFromWhereRidersStand walks to each nurse, clerk, trainer and gym leader
// the way a rider would, from the map's ways in, and uses them from the first tile found that
// reaches them: nurses heal and set the respawn there, clerks open the shop, trainers and
// leaders offer a battle that can be accepted, and leaders offer a rematch once every badge is
// won.
func TestEveryServiceWorksFromWhereRidersStand(t *testing.T) {
	now := time.Now()
	used := map[string]int{}
	for id, m := range World {
		ok := Standable(id)
		for i, n := range m.NPCs {
			if n.Role != "heal" && n.Role != "shop" && n.Role != "trainer" {
				continue
			}
			p := NewPlayer()
			p.Party = []Monster{createMonster(1, 9, MaxLevel)}
			found := false
			for y := range m.H {
				for x := range m.W {
					for dir := range DX {
						if !found && ok(x, y) && m.Reaches(x, y, dir, n) {
							p.Pos, p.Dir, found = Pos{id, x, y}, dir, true
						}
					}
				}
			}
			require.True(t, found, "%s in %s cannot be reached", n.Name, m.Name)
			p.Party[0].HP = 1
			result, err := p.Act(ActTalk, 0, 0, now)
			require.NoError(t, err, "%s in %s from %v", n.Name, m.Name, p.Pos)
			assert.Equal(t, n.Name, result.Speaker)
			used[n.Role]++
			switch n.Role {
			case "heal":
				assert.Equal(t, p.Party[0].MaxHP(), p.Party[0].HP, "%s heals", n.Name)
				require.NotNil(t, p.Respawn)
				assert.Equal(t, p.Pos, *p.Respawn, "%s's clinic is where riders wake", n.Name)
			case "shop":
				assert.Equal(t, "shop", result.Panel, "%s opens the shop", n.Name)
				_, err := p.Act(ActBuy, 0, p.Turn, now)
				assert.NoError(t, err, "buying from %s", n.Name)
			case "trainer":
				require.NotNil(t, result.Offer, n.Name)
				require.Empty(t, result.Offer.Reason, n.Name)
				_, err := p.Act(ActBattle, result.Offer.Arg(), p.Turn, now)
				require.NoError(t, err, "accepting %s's challenge", n.Name)
				assert.NotNil(t, p.Battle, n.Name)
				if b := Trainers[id][i].Badge; b > 0 {
					p.Battle = nil
					for j := range p.Badges {
						p.Badges[j] = true
					}
					result, err = p.Act(ActTalk, 0, p.Turn, now)
					require.NoError(t, err)
					require.NotNil(t, result.Offer)
					assert.True(t, result.Offer.Rematch, "%s offers a rematch", n.Name)
					_, err = p.Act(ActBattle, result.Offer.Arg(), p.Turn, now)
					require.NoError(t, err, "accepting %s's rematch", n.Name)
					assert.True(t, p.Battle.Rematch, n.Name)
				}
			}
		}
	}
	assert.Equal(t, 8, used["heal"])
	assert.Equal(t, 8, used["shop"])
	trainers := 0
	for _, ts := range Trainers {
		trainers += len(ts)
	}
	assert.Equal(t, trainers, used["trainer"])
}

// A strike's beat names its move, a critical hit and a turn lost to sleep, for the client's
// sounds; Struggle names no move.
func TestStrikeBeatsNameTheirMove(t *testing.T) {
	m, target := createMonster(1, 0, 10), createMonster(2, 2, 10)
	_, beat := strike(&m, &target, 0, 1)
	assert.Equal(t, m.Moves()[0]+1, beat.Move)
	for range 200 {
		if target.HP = target.MaxHP(); beat.Crit {
			break
		}
		m.PP[0] = 10
		_, beat = strike(&m, &target, 0, 1)
	}
	assert.True(t, beat.Crit, "a critical hit is marked")

	m.Combat.Condition = Sleep
	_, beat = strike(&m, &target, 0, 1)
	assert.True(t, beat.Asleep)
	assert.Zero(t, beat.Move, "a sleeping monster uses no move")

	clear(m.PP[:])
	_, beat = strike(&m, &target, 4, 1)
	assert.Equal(t, BeatStrike, beat.Kind)
	assert.Zero(t, beat.Move, "Struggle isn't a move in Moves")
}

// A Buff Tonic costs $500 at the shop and restores a monster's whole HP outside battle; a
// Tonic still heals 30. Neither is used up on a monster it can't help.
func TestBuffTonicFullyHealsOutsideBattle(t *testing.T) {
	now := time.Now()
	p := NewPlayer()
	p.Party = []Monster{createMonster(1, 0, 40), createMonster(2, 1, 40), createMonster(3, 2, 40)}
	shop := RoomOf(0, "shop")
	p.Pos = World[shop].ServiceFront(shop, World[shop].NPCs[0])
	const buff = 3
	require.Equal(t, "Buff Tonic", Items[buff].Name)
	require.Equal(t, 500, Items[buff].Price)

	p.Money = 499
	_, err := p.Act(ActBuy, buff, 0, now)
	require.EqualError(t, err, "Not enough cash or room in your bag.")
	assert.Equal(t, 499, p.Money)
	assert.Zero(t, p.Bag[buff])
	p.Money = 1200
	res, err := p.Act(ActBuy, buff, 0, now)
	require.NoError(t, err)
	assert.Equal(t, "Bought Buff Tonic.", res.Text)
	assert.Equal(t, 700, p.Money)
	assert.Equal(t, 1, p.Bag[buff])
	p.Bag[buff] = ItemStackMax
	_, err = p.Act(ActBuy, buff, 0, now)
	require.EqualError(t, err, "Not enough cash or room in your bag.", "a full stack")
	assert.Equal(t, 700, p.Money)
	p.Bag[buff] = 1

	p.Party[0].HP = 1
	p.Party[1].HP = 0
	for _, bad := range []struct {
		name, err string
		op, arg   int
	}{
		{"full HP", "A tonic needs an injured, conscious party monster.", ActItem, ItemTarget(buff, 3)},
		{"fainted", "A tonic needs an injured, conscious party monster.", ActItem, ItemTarget(buff, 2)},
		{"not a monster", "A tonic needs an injured, conscious party monster.", ActItem, ItemTarget(buff, 9)},
		{"a snare", "A tonic needs an injured, conscious party monster.", ActItem, ItemTarget(0, 1)},
		{"none owned", "You don't have that item.", ActItem, ItemTarget(1, 1)},
		{"unknown item", "You don't have that item.", ActItem, ItemTarget(7, 1)},
	} {
		before := p.Clone()
		_, err := p.Act(bad.op, bad.arg, p.Turn, now)
		require.EqualError(t, err, bad.err, bad.name)
		assert.Equal(t, before, p, "%s changes nothing", bad.name)
	}
	_, err = p.Act(ActItem, ItemTarget(buff, 1), p.Turn+1, now)
	assert.Error(t, err, "an item from another turn")

	res, err = p.Act(ActItem, ItemTarget(buff, 1), p.Turn, now)
	require.NoError(t, err)
	assert.Equal(t, "Used a Buff Tonic.", res.Text)
	assert.Equal(t, p.Party[0].MaxHP(), p.Party[0].HP)
	assert.Zero(t, p.Bag[buff])
	p.Party[0].HP = 1
	_, err = p.Act(ActItem, ItemTarget(buff, 1), p.Turn, now)
	require.EqualError(t, err, "You don't have that item.", "the last one is gone")
	assert.Equal(t, 1, p.Party[0].HP)

	// A Tonic heals exactly 30, from the profile or as older clients' ActUse.
	tonics := p.Bag[2]
	res, err = p.Act(ActItem, ItemTarget(2, 1), p.Turn, now)
	require.NoError(t, err)
	assert.Equal(t, "Used a Tonic.", res.Text)
	assert.Equal(t, 31, p.Party[0].HP)
	p.Party[0].HP = p.Party[0].MaxHP() - 5
	_, err = p.Act(ActUse, 1, 0, now)
	require.NoError(t, err)
	assert.Equal(t, p.Party[0].MaxHP(), p.Party[0].HP, "capped at max HP")
	assert.Equal(t, tonics-2, p.Bag[2])
}

// A battle tonic can go to any injured, conscious party monster, not only the one out;
// anything else is refused without using the tonic or the turn.
func TestBattleTonicsHealAnyPartyMonster(t *testing.T) {
	now := time.Now()
	p := NewPlayer()
	p.Party = []Monster{createMonster(1, 0, 30), createMonster(2, 1, 30), createMonster(3, 2, 30), createMonster(4, 0, 30)}
	p.Storage = []Monster{createMonster(5, 1, 30)}
	p.Party[0].HP -= 50
	p.Party[1].HP = 10
	p.Party[2].HP = 0
	p.Storage[0].HP = 10
	p.startBattle("Wild Pogo", true, -1, Trainer{Team: []int{9}, Level: 2})
	tonics := p.Bag[2]
	require.Positive(t, tonics)

	for _, bad := range []struct {
		name string
		arg  int
		err  string
	}{
		{"not a monster", ItemTarget(2, 99), "That monster isn't in your Party."},
		{"in Storage", ItemTarget(2, 5), "That monster isn't in your Party."},
		{"fainted", ItemTarget(2, 3), "A tonic needs an injured, conscious monster."},
		{"full HP", ItemTarget(2, 4), "A tonic needs an injured, conscious monster."},
		{"snare at a party monster", ItemTarget(0, 2), "Snares are thrown at the opposing monster."},
		{"unknown item", ItemTarget(7, 2), "You don't have that item."},
	} {
		before := p.Clone()
		_, err := p.Act(ActItem, bad.arg, p.Turn, now)
		require.EqualError(t, err, bad.err, bad.name)
		assert.Equal(t, before, p, "%s changes nothing", bad.name)
	}

	turn, active := p.Turn, p.Party[0].HP
	res, err := p.Act(ActItem, ItemTarget(2, 2), turn, now)
	require.NoError(t, err)
	assert.Equal(t, 40, p.Party[1].HP, "the benched monster gains the tonic's 30 HP")
	assert.Equal(t, 0, p.Battle.Active, "without being sent in")
	assert.Equal(t, tonics-1, p.Bag[2])
	assert.Equal(t, turn+1, p.Turn)
	require.Len(t, res.Beats, 2)
	assert.Equal(t, BeatHeal, res.Beats[0].Kind)
	assert.Equal(t, p.Party[1], res.Beats[0].Monster)
	assert.Equal(t, "Used a Tonic on "+Dex[1].Name+".", res.Beats[0].Text)
	assert.Equal(t, BeatStrike, res.Beats[1].Kind, "then the opponent acts")
	assert.Equal(t, 0, res.Beats[1].Side)
	// The strike may miss, so check its target rather than a change in HP.
	assert.Equal(t, p.Party[0].ID, res.Beats[1].Monster.ID, "against the monster that is out")
	assert.LessOrEqual(t, p.Party[0].HP, active)
	assert.Equal(t, 10, p.Storage[0].HP)

	// Naming the active monster, or no monster as older clients do, heals the one out.
	for i, arg := range []int{ItemTarget(2, 1), 2} {
		before := p.Party[0].HP
		res, err = p.Act(ActItem, arg, p.Turn, now)
		require.NoError(t, err)
		assert.Equal(t, tonics-2-i, p.Bag[2])
		assert.Equal(t, "Used a Tonic.", res.Beats[0].Text)
		assert.Equal(t, min(p.Party[0].MaxHP(), before+30), res.Beats[0].Monster.HP)
	}

	// A Buff Tonic restores all of a monster's HP; on a monster it can't help it isn't used.
	p.Bag[3] = 1
	for _, arg := range []int{ItemTarget(3, 3), ItemTarget(3, 4)} {
		before := p.Clone()
		_, err = p.Act(ActItem, arg, p.Turn, now)
		require.EqualError(t, err, "A tonic needs an injured, conscious monster.")
		assert.Equal(t, before, p)
	}
	p.Party[1].HP = 1
	res, err = p.Act(ActItem, ItemTarget(3, 2), p.Turn, now)
	require.NoError(t, err)
	assert.Equal(t, p.Party[1].MaxHP(), p.Party[1].HP)
	assert.Zero(t, p.Bag[3])
	assert.Equal(t, "Used a Buff Tonic on "+Dex[1].Name+".", res.Beats[0].Text)
	_, err = p.Act(ActItem, ItemTarget(3, 2), p.Turn, now)
	require.EqualError(t, err, "You don't have that item.")
}

// halfHPMonsters are two level-20 monsters, one with an even and one with an odd max HP.
func halfHPMonsters(t *testing.T) (even, odd Monster) {
	t.Helper()
	for s := range Dex {
		m := createMonster(10+s, s, 20)
		if m.MaxHP()%2 == 0 && even.ID == 0 {
			even = m
		} else if m.MaxHP()%2 == 1 && odd.ID == 0 {
			odd = m
		}
	}
	require.True(t, even.ID != 0 && odd.ID != 0, "species with even and odd max HP")
	return even, odd
}

// A Cordial costs $1,000 and brings a fainted monster back to exactly half its max HP,
// rounded down; it is spent only on a fainted Party monster.
func TestCordialRevivesToHalfHP(t *testing.T) {
	now := time.Now()
	const cordial = 4
	require.Equal(t, "Cordial", Items[cordial].Name)
	require.Equal(t, 1000, Items[cordial].Price)
	assert.Equal(t, "Restores a fainted monster to half HP.", Items[cordial].Description())
	assert.True(t, Items[cordial].Usable() && Items[cordial].Revives() && !Items[cordial].Heals())

	p := NewPlayer()
	even, odd := halfHPMonsters(t)
	conscious := createMonster(1, 1, 20)
	conscious.HP--
	p.Party = []Monster{conscious, even, odd}
	p.Party[1].HP, p.Party[2].HP = 0, 0
	p.Party[2].Combat.Condition = PoisonStatus
	shop := RoomOf(0, "shop")
	p.Pos = World[shop].ServiceFront(shop, World[shop].NPCs[0])

	p.Money = 999
	_, err := p.Act(ActBuy, cordial, 0, now)
	require.EqualError(t, err, "Not enough cash or room in your bag.")
	assert.Equal(t, 999, p.Money)
	assert.Zero(t, p.Bag[cordial])
	p.Money = 2000
	for range 2 {
		res, err := p.Act(ActBuy, cordial, 0, now)
		require.NoError(t, err)
		assert.Equal(t, "Bought Cordial.", res.Text)
	}
	assert.Zero(t, p.Money)
	assert.Equal(t, 2, p.Bag[cordial])

	for _, bad := range []struct {
		name string
		arg  int
	}{{"conscious", ItemTarget(cordial, conscious.ID)}, {"not a monster", ItemTarget(cordial, 99)}} {
		before := p.Clone()
		_, err := p.Act(ActItem, bad.arg, p.Turn, now)
		require.EqualError(t, err, "A Cordial needs a fainted party monster.", bad.name)
		assert.Equal(t, before, p, "%s spends nothing", bad.name)
	}
	before := p.Clone()
	_, err = p.Act(ActItem, ItemTarget(2, even.ID), p.Turn, now)
	require.EqualError(t, err, "A tonic needs an injured, conscious party monster.", "a Tonic can't revive")
	assert.Equal(t, before, p)

	res, err := p.Act(ActItem, ItemTarget(cordial, even.ID), p.Turn, now)
	require.NoError(t, err)
	assert.Equal(t, "Used a Cordial.", res.Text)
	assert.Equal(t, even.MaxHP()/2, p.Party[1].HP, "exactly half of an even max HP")
	assert.Equal(t, 1, p.Bag[cordial])
	res, err = p.Act(ActItem, ItemTarget(cordial, odd.ID), p.Turn, now)
	require.NoError(t, err)
	assert.Equal(t, (odd.MaxHP()-1)/2, p.Party[2].HP, "half of an odd max HP, rounded down")
	assert.Zero(t, p.Party[2].Combat, "revived without the condition it fainted with")
	assert.Zero(t, p.Bag[cordial])
	p.Party[1].HP = 0
	_, err = p.Act(ActItem, ItemTarget(cordial, even.ID), p.Turn, now)
	require.EqualError(t, err, "You don't have that item.", "the last one is gone")
	assert.Zero(t, p.Party[1].HP)
}

// In battle a Cordial revives a benched fainted monster without sending it in, and the
// opponent then acts. It is refused, spending nothing, on conscious monsters and while a
// fainted active monster waits to be replaced.
func TestBattleCordialRevivesTheBench(t *testing.T) {
	now := time.Now()
	const cordial = 4
	p := NewPlayer()
	even, _ := halfHPMonsters(t)
	p.Party = []Monster{createMonster(1, 1, 30), even, createMonster(3, 2, 30)}
	p.Party[1].HP = 0
	p.Bag[cordial] = 2
	p.startBattle("Wild Pogo", true, -1, Trainer{Team: []int{9}, Level: 2})

	for _, arg := range []int{ItemTarget(cordial, 1), cordial, ItemTarget(cordial, 3)} {
		before := p.Clone()
		_, err := p.Act(ActItem, arg, p.Turn, now)
		require.EqualError(t, err, "A Cordial needs a fainted monster.")
		assert.Equal(t, before, p)
	}

	turn := p.Turn
	res, err := p.Act(ActItem, ItemTarget(cordial, even.ID), turn, now)
	require.NoError(t, err)
	assert.Equal(t, even.MaxHP()/2, p.Party[1].HP)
	assert.Equal(t, 0, p.Battle.Active, "revived on the bench")
	assert.Equal(t, 1, p.Bag[cordial])
	assert.Equal(t, turn+1, p.Turn)
	require.GreaterOrEqual(t, len(res.Beats), 2)
	assert.Equal(t, BeatHeal, res.Beats[0].Kind)
	assert.Equal(t, "Used a Cordial on "+Dex[even.Species].Name+".", res.Beats[0].Text)
	assert.Equal(t, p.Party[0].ID, res.Beats[1].Monster.ID, "then the opponent strikes the one out")

	// With the active monster fainted, only a switch is accepted.
	p.Party[0].HP, p.Party[2].HP = 0, 0
	before := p.Clone()
	for _, arg := range []int{ItemTarget(cordial, 1), ItemTarget(cordial, 3), cordial} {
		_, err = p.Act(ActItem, arg, p.Turn, now)
		require.EqualError(t, err, "Switch to a conscious monster.")
		assert.Equal(t, before, p)
	}
	_, err = p.Act(ActSwitch, even.ID, p.Turn, now)
	require.NoError(t, err)
	assert.Equal(t, 1, p.Battle.Active)
}
