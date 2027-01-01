package game

import "fmt"

type Element uint8

const (
	Fire Element = iota
	Water
	Grass
	Normal
	Electric
	Flying
	Ice
	Poison
)

var Elements = [...]string{"Fire", "Water", "Grass", "Normal", "Electric", "Flying", "Ice", "Poison"}

type Move struct {
	Name           string
	Type           Element
	Power, Aim, PP int
	Effect         MoveEffect
	Description    string
}

type MoveEffect uint8

const (
	Plain MoveEffect = iota
	Burn
	PoisonStatus
	Sleep
	Heal
	Boost
	Guard
	Haste
	Focus
	Blur
	Priority
	Recoil
	Drain
)

var Moves = [...]Move{
	{"Bump", Normal, 26, 100, 25, Plain, "A reliable nudge."},
	{"Scratch", Normal, 34, 96, 20, Plain, "Rakes the target."},
	{"Sparks", Fire, 38, 96, 16, Plain, "Scatters hot sparks."},
	{"Backfire", Fire, 65, 87, 10, Plain, "A blast of trapped heat."},
	{"Spout", Water, 38, 96, 16, Plain, "Fires a jet of water."},
	{"Torrent", Water, 65, 87, 10, Plain, "Hits with a rushing wave."},
	{"Burr Shot", Grass, 38, 96, 16, Plain, "Fires a sharp seed."},
	{"Bramble", Grass, 65, 87, 10, Plain, "Lashes out with thorny vines."},
	{"Side Swipe", Normal, 47, 94, 15, Plain, "A broad strike from the side."},
	{"Slam", Normal, 72, 81, 8, Plain, "A heavy blow that can miss."},
	{"Warm Snap", Fire, 31, 100, 24, Plain, "A small, reliable flame."},
	{"Hotfoot", Fire, 42, 94, 16, Plain, "Scorches the ground underfoot."},
	{"Singe", Fire, 35, 92, 12, Burn, "May burn, lowering the target's attack."},
	{"Flash", Fire, 25, 100, 16, Priority, "Acts before ordinary attacks."},
	{"Stoke", Fire, 0, 100, 12, Boost, "Raises the user's attack for this battle."},
	{"Flare", Fire, 83, 73, 5, Plain, "A powerful, unpredictable flare."},
	{"Cautery", Fire, 0, 100, 5, Heal, "Restores a quarter of the user's HP."},
	{"Ash Cloud", Fire, 28, 94, 12, Blur, "Kicks up ash to lower the target's accuracy."},
	{"Heat Crash", Fire, 78, 92, 7, Recoil, "A heavy hit that also hurts the user."},
	{"Kiln", Fire, 57, 91, 10, Plain, "Bakes the air around the target."},
	{"Spritz", Water, 31, 100, 24, Plain, "A small, reliable splash."},
	{"Rip Curl", Water, 45, 98, 16, Plain, "Catches the target in a curling wave."},
	{"Riptide", Water, 82, 74, 5, Plain, "A strong current that's tricky to aim."},
	{"Skitter", Water, 25, 100, 16, Priority, "Skips across the surface to attack first."},
	{"Shell Up", Water, 0, 100, 12, Guard, "Raises the user's defense for this battle."},
	{"Breakwater", Water, 68, 87, 8, Plain, "Crashes over the target."},
	{"Silt", Water, 29, 94, 12, Blur, "Clouds the target's vision."},
	{"Soak", Water, 0, 100, 5, Heal, "Restores a quarter of the user's HP."},
	{"Ebb", Water, 43, 95, 10, Drain, "Recovers half the damage dealt."},
	{"Undertow", Water, 73, 89, 7, Recoil, "Pulls both fighters into a rough current."},
	{"Seed Flick", Grass, 31, 100, 24, Plain, "A small, reliable seed toss."},
	{"Root In", Grass, 0, 100, 12, Guard, "Raises the user's defense for this battle."},
	{"Maulch", Grass, 49, 94, 14, Plain, "Hammers with a clump of packed roots."},
	{"Switchgrass", Grass, 25, 100, 16, Priority, "A quick blade of grass that strikes first."},
	{"Ivy Itch", Grass, 33, 94, 12, PoisonStatus, "May poison for three actions; poison cannot KO."},
	{"Windfall", Grass, 84, 74, 5, Plain, "Drops a heavy branch, if it hits."},
	{"Sap Tap", Grass, 44, 95, 10, Drain, "Recovers half the damage dealt."},
	{"New Leaf", Grass, 0, 100, 5, Heal, "Restores a quarter of the user's HP."},
	{"Drowse", Grass, 0, 75, 5, Sleep, "Puts the target to sleep for its next attack."},
	{"Bristle", Grass, 56, 90, 12, Plain, "Drives in stiff bristles."},
	{"Nip", Normal, 30, 100, 24, Plain, "A small, reliable bite."},
	{"Rattle", Normal, 41, 96, 18, Plain, "Hits with a shaking tackle."},
	{"Dropkick", Normal, 77, 89, 7, Recoil, "A hard kick with recoil."},
	{"Quickstep", Normal, 25, 100, 16, Priority, "Darts in before ordinary attacks."},
	{"Eyes Up", Normal, 0, 100, 12, Focus, "Raises the user's accuracy for this battle."},
	{"Scamper", Normal, 0, 100, 12, Haste, "Raises the user's speed for this battle."},
	{"Wallop", Normal, 85, 72, 5, Plain, "An enormous, inaccurate hit."},
	{"Catch Breath", Normal, 0, 100, 5, Heal, "Restores a quarter of the user's HP."},
	{"Feint", Normal, 38, 98, 12, Blur, "Distracts the target, lowering accuracy."},
	{"Pounce", Normal, 53, 91, 12, Plain, "Springs into the target."},
	{"Live Wire", Electric, 39, 96, 16, Plain, "A quick crackle of stored charge."},
	{"Static", Electric, 30, 94, 12, Blur, "A static pop distracts the target."},
	{"Arc", Electric, 68, 87, 8, Plain, "A bright arc jumps to the target."},
	{"Ground Loop", Electric, 0, 100, 12, Boost, "Builds charge and raises the user's attack."},
	{"Thunderhead", Electric, 82, 74, 5, Plain, "A heavy, hard-to-aim burst of lightning."},
	{"Wing Flick", Flying, 34, 100, 20, Plain, "Snaps a wing to send a sharp gust."},
	{"Downburst", Flying, 49, 92, 12, Plain, "Drops a column of air onto the target."},
	{"Feather Haze", Flying, 31, 94, 12, Blur, "Scatters down to obscure the target's aim."},
	{"Skyguard", Flying, 0, 100, 12, Guard, "Banks into the wind to raise defense."},
	{"Skybreaker", Flying, 79, 78, 6, Plain, "Plunges from high above to strike."},
	{"Snowcap", Ice, 34, 100, 20, Plain, "A chilly burst of powdery snow."},
	{"Sleet", Ice, 43, 95, 14, Plain, "Stinging pellets of sleet strike the target."},
	{"Ice Shard", Ice, 28, 100, 16, Priority, "A sharp shard flies before other attacks."},
	{"Whiteout", Ice, 30, 94, 12, Blur, "A gust of snow clouds the target's vision."},
	{"Glacier", Ice, 84, 74, 5, Plain, "A massive, slow-moving slab of ice."},
	{"Nettle", Poison, 32, 96, 18, PoisonStatus, "A prickly hit that may poison the target."},
	{"Miasma", Poison, 43, 92, 12, PoisonStatus, "A sour cloud that may poison the target."},
	{"Toxin Tap", Poison, 35, 96, 14, Drain, "A poisonous nip that restores some HP."},
	{"Hazewash", Poison, 29, 94, 12, Blur, "A drifting haze blurs the target's aim."},
	{"Black Sludge", Poison, 74, 82, 7, Plain, "A heavy splash of thick, dark ooze."},
	{"Rattletrap", Normal, 38, 98, 16, Plain, "A rattling body check."},
	{"Keen Look", Normal, 0, 100, 12, Focus, "Studies the target and improves accuracy."},
	{"Tailwind", Normal, 0, 100, 12, Haste, "A quick gust raises the user's speed."},
	{"Puffball", Grass, 36, 94, 14, PoisonStatus, "Fires a fuzzy seed that may poison."},
	{"Reef Rush", Water, 56, 91, 10, Priority, "Surges forward with a quick wave."},
	{"Cinder Cone", Fire, 54, 91, 10, Burn, "A burst of hot ash may leave a burn."},
	{"Frostbite", Ice, 52, 90, 10, Plain, "A concentrated blast of biting cold."},
	{"Wave Skim", Flying, 42, 97, 16, Plain, "Skims the surface before sweeping upward."},
	{"Oil Slick", Poison, 0, 83, 8, PoisonStatus, "Spills a slick that may poison the target."},
	{"Spark Plug", Electric, 46, 94, 12, Priority, "A snap of current strikes first."},
	{"Snowdrift", Ice, 58, 88, 9, Guard, "Piles snow around the user for defense."},
	{"Spiral Dive", Flying, 68, 84, 8, Recoil, "Spins into a dive that jars the user on impact."},
	{"Cleanse", Normal, 0, 100, 5, Heal, "Restores a quarter of the user's HP."},
	{"Bog Breath", Poison, 47, 90, 10, PoisonStatus, "A breath of swamp gas may poison the target."},
	{"Siphon Spark", Electric, 44, 95, 10, Drain, "Draws current from the target and recovers half the damage dealt."},
	{"Short Circuit", Electric, 76, 90, 7, Recoil, "A reckless surge that shocks the user too."},
	{"Hibernate", Ice, 0, 100, 5, Heal, "Curls up in the cold to restore a quarter of the user's HP."},
	{"Avalanche", Ice, 78, 88, 7, Recoil, "Brings down a slide of snow that buries the user too."},
	{"Quick Sting", Poison, 28, 100, 16, Priority, "A darting sting that strikes before ordinary attacks."},
	{"Slime Coat", Poison, 0, 100, 12, Guard, "Coats the user in slime to raise its defense for this battle."},
}

type Lesson struct{ Level, Move int }

type Species struct {
	Name, Description   string
	Type                Element
	HP, ATK, DEF, Speed int
	Catch, Curve        int
	Lessons             []Lesson
	Habitats            []string
}

var legacyDex = [...]Species{
	{"Smog", "A kiln gecko that basks on warm curbs.", Fire, 28, 15, 11, 14, 58, 9, []Lesson{{1, 0}, {1, 2}, {7, 1}, {12, 3}}, []string{"Sunline", "Red Grade"}},
	{"Skim", "A skimboard-flat ray with a bright sail.", Water, 30, 13, 12, 13, 61, 9, []Lesson{{1, 0}, {1, 4}, {7, 8}, {12, 5}}, []string{"Sunline", "Sawgrass"}},
	{"Burr", "A round quail in a jacket of hooked seeds.", Grass, 31, 12, 14, 12, 62, 9, []Lesson{{1, 0}, {1, 6}, {7, 1}, {12, 7}}, []string{"Sunline", "Sawgrass"}},
	{"Rev", "An armadillo whose plates glow under load.", Fire, 34, 16, 16, 9, 44, 11, []Lesson{{1, 0}, {1, 2}, {8, 8}, {14, 3}}, []string{"Red Grade"}},
	{"Wick", "A long-legged brush bird with a live coal crest.", Fire, 26, 17, 10, 19, 40, 11, []Lesson{{1, 1}, {1, 2}, {9, 8}, {15, 3}}, []string{"Red Grade"}},
	{"Gulp", "A blue pelican that stores rain in its pouch.", Water, 35, 14, 13, 11, 52, 10, []Lesson{{1, 0}, {1, 4}, {8, 8}, {13, 5}}, []string{"Sunline", "Sawgrass"}},
	{"Lock", "A squat gator that shuts its jaw like a gate.", Water, 35, 18, 15, 8, 40, 11, []Lesson{{1, 1}, {1, 4}, {9, 8}, {14, 5}}, []string{"Sawgrass"}},
	{"Sedge", "A marsh snake with a crown of reed blades.", Grass, 27, 16, 11, 18, 48, 10, []Lesson{{1, 1}, {1, 6}, {8, 8}, {13, 7}}, []string{"Sawgrass", "Cypress Trail"}},
	{"Knap", "A broad tortoise with a succulent garden shell.", Grass, 39, 13, 19, 7, 42, 11, []Lesson{{1, 0}, {1, 6}, {8, 8}, {14, 7}}, []string{"Sawgrass"}},
	{"Pogo", "A black-tailed hare that hops over mailboxes.", Normal, 27, 14, 10, 20, 66, 8, []Lesson{{1, 0}, {1, 1}, {7, 8}, {12, 9}}, []string{"Sunline", "Red Grade"}},
}

// Effect is row=attacking element, column=defending element; values are percentages.
// The original Fire/Water/Grass/Normal interactions remain unchanged. Grass beats
// Electric and is neutral against Ice, so Electric has a weakness and Grass isn't
// resisted by most elements.
var Effect = [8][8]int{
	{50, 50, 200, 100, 100, 100, 200, 100},   // Fire
	{200, 50, 50, 100, 100, 100, 100, 100},   // Water
	{50, 200, 50, 100, 200, 50, 100, 50},     // Grass
	{100, 100, 100, 100, 100, 100, 100, 100}, // Normal
	{100, 200, 50, 100, 50, 200, 100, 100},   // Electric
	{100, 100, 200, 100, 50, 100, 50, 200},   // Flying
	{50, 50, 200, 100, 100, 200, 50, 100},    // Ice
	{100, 100, 200, 100, 100, 100, 100, 50},  // Poison
}

type Item struct {
	Name        string
	Price, Heal int
	Catch       int
	// Full restores all of a monster's HP in place of Heal.
	Full bool
	// Revive brings a fainted monster back with ReviveHP.
	Revive bool
}

const (
	ItemStackMax    = 99
	catchBase       = 100
	catchMaxHPScale = 3
	catchHPWeight   = 2
	catchMin        = 5
	catchMax        = 95
)

// Items' indices are saved and sent as Bag slots, so new items are appended.
var Items = [...]Item{{Name: "Snare", Price: 30, Catch: catchBase}, {Name: "Grip Snare", Price: 70, Catch: 150},
	{Name: "Tonic", Price: 25, Heal: 30}, {Name: "Buff Tonic", Price: 500, Full: true},
	{Name: "Cordial", Price: 1000, Revive: true}}

// Heals is whether the item restores HP to an injured, conscious monster.
func (i Item) Heals() bool { return i.Heal > 0 || i.Full }

// Revives is whether the item brings a fainted monster back.
func (i Item) Revives() bool { return i.Revive }

// Usable is whether the item is used on one of the rider's own monsters.
func (i Item) Usable() bool { return i.Heals() || i.Revives() }

// CanUse is whether the item would help m: a heal needs an injured, conscious monster and
// a revive a fainted one.
func (i Item) CanUse(m Monster) bool {
	switch {
	case i.Revives():
		return m.HP == 0
	case i.Heals():
		return m.HP > 0 && m.HP < m.MaxHP()
	}
	return false
}

// ReviveHP is the HP a revived m comes back with: half its max HP, rounded down, at least 1.
func ReviveHP(m Monster) int { return max(1, m.MaxHP()/2) }

// Description is the item's player-facing summary, without the rules behind it.
func (i Item) Description() string {
	switch {
	case i.Revives():
		return "Restores a fainted monster to half HP."
	case i.Full:
		return "Fully restores an injured, conscious monster's HP."
	case i.Heal > 0:
		return fmt.Sprintf("Heals an injured, conscious monster by %d HP, up to max HP.", i.Heal)
	case i.Catch == catchBase:
		return "Catches wild monsters."
	default:
		return "A stronger snare that catches wild monsters more reliably."
	}
}
