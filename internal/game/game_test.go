package game

import (
	"strings"
	"testing"
	"time"
)

func TestEffectivenessAndDamage(t *testing.T) {
	want := [4][4]int{{50, 50, 200, 100}, {200, 50, 50, 100}, {50, 200, 50, 100}, {100, 100, 100, 100}}
	if Effect != want {
		t.Fatalf("effectiveness: %v", Effect)
	}
	attacker, defender := createMonster(1, 0, 5), createMonster(2, 2, 5)
	mv := Moves[2]
	if got := Damage(attacker, defender, mv, 100, false); got != 32 {
		t.Fatalf("super-effective damage = %d, want 32", got)
	}
	if got := Damage(attacker, defender, mv, 100, true); got != 48 {
		t.Fatalf("critical damage = %d, want 48", got)
	}
	if got := Damage(attacker, defender, mv, 85, false); got != 27 {
		t.Fatalf("damage at minimum roll = %d, want 27", got)
	}
}

func TestExperienceAndPP(t *testing.T) {
	m := createMonster(1, 0, 6)
	m.PP[0] = 1
	m.HP -= 5
	if !m.Earn(m.NextXP()+1) || m.Level != 7 || m.XP != 1 || m.HP != m.MaxHP()-5 || m.PP[0] != 1 || m.PP[2] != Moves[1].PP {
		t.Fatalf("incorrect level transition: %+v", m)
	}
	m.Earn(10_000_000)
	if m.Level != MaxLevel || m.XP != 0 || m.Earn(500) {
		t.Fatalf("did not enforce level cap: %+v", m)
	}
}

func TestCaptureChance(t *testing.T) {
	m := createMonster(0, 9, 3)
	full := CaptureChance(m, Items[0])
	m.HP = 1
	weak := CaptureChance(m, Items[0])
	strong := CaptureChance(m, Items[1])
	if full != 22 || weak <= full || strong != 95 {
		t.Fatalf("unexpected chances: %d %d %d", full, weak, strong)
	}
	if got := CaptureChance(m, Item{Catch: 1}); got != 5 {
		t.Fatalf("minimum chance = %d", got)
	}
}

func TestCaptureConsumesItemAndStoresOverflow(t *testing.T) {
	p := NewPlayer()
	p.Bag[1] = 3
	p.NextID = 7
	for i := range PartyMax {
		p.Party = append(p.Party, createMonster(i+1, 0, 5))
	}
	p.startBattle("Wild Pogo", true, -1, Trainer{Team: []int{9}, Level: 3})
	enemy := p.Battle.Foes[0]
	enemy.HP = 1
	if _, ok := p.throwSnare(enemy, 1, 99); ok || p.Bag[1] != 2 || p.Battle == nil || p.NextID != 7 {
		t.Fatal("a failed throw must spend one item without acquiring a monster")
	}
	res, ok := p.throwSnare(enemy, 1, 0)
	if !ok || p.Bag[1] != 1 || p.Battle != nil || len(p.Party) != PartyMax || len(p.Storage) != 1 ||
		p.Storage[0].ID != 7 || p.Storage[0].Species != 9 || p.Storage[0].HP != 1 || !strings.Contains(res.Text, "storage") {
		t.Fatalf("overflow capture: %+v %+v", p, res)
	}
}

func TestMapConnectivityAndCollision(t *testing.T) {
	if _, ok := Step(Start, 17); ok {
		t.Fatal("accepted invalid direction")
	}
	if _, ok := Step(Pos{0, 7, 11}, 3); ok {
		t.Fatal("walked through an NPC")
	}
	if _, ok := Step(Pos{1, 15, 20}, 0); ok {
		t.Fatal("walked through deep water")
	}
	if got, ok := Step(Pos{0, 30, 12}, 2); !ok || got != (Pos{1, 1, 12}) {
		t.Fatalf("east exit = %+v, %v", got, ok)
	}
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
			for dir := range DX {
				canTalk = canTalk || seen[Pos{id, n.X + DX[dir], n.Y + DY[dir]}]
			}
			if !canTalk {
				t.Errorf("%s in %s is unreachable", n.Name, m.Name)
			}
		}
	}
}

func TestInventoryAndPartyOwnership(t *testing.T) {
	now := time.Now()
	p := NewPlayer()
	if _, err := p.Act(ActStarter, 0, 0, now); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Act(ActBuy, 0, 0, now); err == nil {
		t.Fatal("purchase outside shop accepted")
	}
	p.Pos = Pos{0, 14, 11}
	if _, err := p.Act(ActBuy, 0, 0, now); err != nil || p.Money != 110 || p.Bag[0] != 6 {
		t.Fatalf("purchase: %v %+v", err, p)
	}
	p.Party[0].HP--
	if _, err := p.Act(ActUse, 123, 0, now); err == nil || p.Bag[2] != 3 {
		t.Fatal("invalid monster consumed a tonic")
	}
	if _, err := p.Act(ActUse, p.Party[0].ID, 0, now); err != nil || p.Bag[2] != 2 || p.Party[0].HP != p.Party[0].MaxHP() {
		t.Fatal("valid tonic failed", err)
	}
	if _, err := p.Act(ActDeposit, p.Party[0].ID, 0, now); err == nil {
		t.Fatal("allowed last monster to be stored")
	}
	p.Party = append(p.Party, createMonster(2, 1, 5))
	if _, err := p.Act(ActDeposit, 2, 0, now); err != nil || len(p.Storage) != 1 {
		t.Fatal("storage failed", err)
	}
	if _, err := p.Act(ActLead, 2, 0, now); err == nil {
		t.Fatal("allowed storage monster to lead")
	}
	if _, err := p.Act(ActWithdraw, 2, 0, now); err != nil || len(p.Party) != 2 || len(p.Storage) != 0 {
		t.Fatal("withdraw failed", err)
	}
}

func TestBattleTurnsBadgesAndRecovery(t *testing.T) {
	now := time.Now()
	p := NewPlayer()
	p.Act(ActStarter, 2, 0, now)
	p.Party[0] = createMonster(1, 2, 30)
	p.Pos = Pos{7, 8, 5}
	if _, err := p.Act(ActTalk, 0, 0, now); err != nil {
		t.Fatal(err)
	}

	turn := p.Turn
	for _, bad := range []struct{ op, arg, turn int }{{ActAttack, 1, turn - 1}, {ActSwitch, 99, turn}, {ActItem, 0, turn}, {ActFlee, 0, turn}, {ActMove, 2, turn}} {
		if _, err := p.Act(bad.op, bad.arg, bad.turn, now); err == nil || p.Turn != turn {
			t.Fatalf("accepted invalid turn: %+v", bad)
		}
	}
	for i := 0; i < 8 && p.Battle != nil; i++ {
		if _, err := p.Act(ActAttack, 1, p.Turn, now); err != nil {
			t.Fatal(err)
		}
	}
	if p.Battle != nil || !p.Badges[0] || p.Money != 350 {
		t.Fatalf("leader win did not save rewards: %+v", p)
	}
	p.Party[0].HP = 1
	p.startBattle("Wild Wick", true, -1, Trainer{Team: []int{4}, Level: 50})
	for i := 0; i < 15 && p.Battle != nil; i++ {
		result, err := p.Act(ActAttack, 0, p.Turn, now)
		if err != nil {
			t.Fatal(err)
		}
		if p.Battle == nil && !strings.Contains(result.Text, "fainted") {
			t.Fatal(result.Text)
		}
	}
	if p.Pos != Start || p.Party[0].HP != p.Party[0].MaxHP() {
		t.Fatal("defeat did not recover")
	}
}

func TestAllGymsAwardDistinctBadges(t *testing.T) {
	p := NewPlayer()
	p.Party = []Monster{createMonster(1, 9, MaxLevel)}
	now := time.Now()
	for id := 7; id <= 9; id++ {
		p.Pos = Pos{id, 8, 5}
		if _, err := p.Act(ActTalk, 0, 0, now); err != nil {
			t.Fatal(err)
		}
		for p.Battle != nil {
			_, err := p.Act(ActAttack, 0, p.Turn, now)
			if err != nil {
				t.Fatal(err)
			}
		}
		if !p.Badges[id-7] {
			t.Errorf("%s awarded no badge", World[id].Name)
		}
	}
	if _, err := p.Act(ActTalk, 0, 0, now); err == nil {
		t.Fatal("leader can pay out twice")
	}
}
