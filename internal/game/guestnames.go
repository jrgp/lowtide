package game

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/cespare/xxhash/v2"
)

// guestNamesVersion selects the pool guests without a custom name are named from. Every
// such guest's name depends on the pool, so released pools never change: changing this
// renames them all at once, and is only for a deliberate new pool such as guestNamesV2.
const guestNamesVersion = 1

// guestNamesV1 pairs every adjective with every noun: 50 × 50 = 2,500 names. Frozen; see
// TestGuestNamesV1AreFrozen.
var guestNamesV1 = pairs(
	[...]string{"Misty", "Salt", "Tide", "Blue", "Coral", "Wild", "Bright", "Quiet", "Storm", "Sunny",
		"Drift", "Brave", "Calm", "Swift", "Lucky", "Sandy", "Foamy", "Breezy", "Rainy", "Sea",
		"Reef", "Shore", "Surf", "Wave", "Kelp", "Pearl", "Amber", "Jade", "Frost", "Golden",
		"Copper", "Teal", "Azure", "Clever", "Gentle", "Jolly", "Merry", "Nimble", "Plucky", "Bold",
		"Keen", "Cozy", "Dawn", "Dusk", "Moon", "Star", "Sunlit", "Cove", "Harbor", "Mossy"},
	[...]string{"Gull", "Fox", "Otter", "Crab", "Hare", "Manta", "Seal", "Eel", "Heron", "Pup",
		"Ray", "Tern", "Puffin", "Plover", "Whale", "Orca", "Squid", "Clam", "Oyster", "Shrimp",
		"Urchin", "Walrus", "Marlin", "Turtle", "Wren", "Finch", "Robin", "Lark", "Owl", "Hawk",
		"Osprey", "Egret", "Kite", "Newt", "Frog", "Minnow", "Trout", "Salmon", "Koi", "Lynx",
		"Fawn", "Pony", "Stoat", "Snail", "Prawn", "Shell", "Anchor", "Comet", "Beacon", "Skiff"},
)

func pairs(adjectives, nouns [50]string) []string {
	out := make([]string, 0, len(adjectives)*len(nouns))
	for _, a := range adjectives {
		for _, n := range nouns {
			out = append(out, a+" "+n)
		}
	}
	return out
}

func guestNamePool(version int) []string {
	switch version {
	case 1:
		return guestNamesV1
	}
	return nil
}

// GuestNames is a copy of the pool guests are named from.
func GuestNames() []string { return slices.Clone(guestNamePool(guestNamesVersion)) }

// GuestName is the generated name of a guest without a custom name. It is
// pool[xxhash.Sum64String(strconv.FormatInt(id, 10)) % len(pool)]: the guest's stable
// player ID picks it, so it never changes while the account lasts and is never stored.
// Different guests may share a name; players are always identified by ID.
func GuestName(id int64) string {
	return guestNameFrom(guestNamePool(guestNamesVersion), id)
}

func guestNameFrom(pool []string, id int64) string {
	if len(pool) == 0 {
		return fmt.Sprintf("Rider %d", id)
	}
	return pool[xxhash.Sum64String(strconv.FormatInt(id, 10))%uint64(len(pool))]
}

// DisplayName is the one name shown for a player everywhere: their custom name if they
// have one, else a guest's generated name, else (a Discord account whose names don't fit
// the game's alphabet) "Rider <id>". Guests are players without a Discord account.
func DisplayName(id int64, guest bool, custom string) string {
	switch {
	case custom != "":
		return custom
	case guest:
		return GuestName(id)
	}
	return fmt.Sprintf("Rider %d", id)
}
