package game

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

//go:embed roster.json
var rosterData []byte

type encounterSlot struct{ species, weight int }

// Routes lists every map with wild encounters and the level range found there. Pools
// come from the route column of roster.json plus the provisional slots given here.
var routes = map[int]struct {
	lo, hi int
	slots  []encounterSlot
}{
	1:  {2, 4, []encounterSlot{{9, 19}, {5, 10}, {0, 7}, {1, 7}, {2, 7}}},
	3:  {6, 8, []encounterSlot{{5, 9}, {6, 8}, {7, 9}, {8, 8}, {1, 7}, {2, 7}}},
	5:  {10, 12, []encounterSlot{{3, 10}, {4, 10}, {7, 10}, {9, 10}, {0, 8}}},
	14: {3, 5, []encounterSlot{{1, 12}, {5, 12}, {12, 10}, {13, 10}, {20, 8}, {16, 8}, {9, 6}}},
	15: {4, 6, []encounterSlot{{2, 12}, {9, 12}, {23, 10}, {26, 8}, {28, 6}}},
	21: {5, 7, []encounterSlot{{14, 12}, {24, 10}, {20, 10}, {13, 8}, {30, 5}}},
	16: {12, 14, []encounterSlot{{18, 12}, {21, 10}, {22, 10}, {31, 8}, {47, 6}}},
	17: {15, 18, []encounterSlot{{43, 12}, {34, 10}, {37, 10}, {32, 8}, {44, 6}}},
	18: {24, 28, []encounterSlot{{6, 12}, {7, 12}, {27, 10}, {38, 8}, {39, 8}, {29, 6}}},
	19: {28, 32, []encounterSlot{{46, 12}, {49, 10}, {48, 10}, {45, 8}, {42, 6}}},
	20: {34, 38, []encounterSlot{{47, 12}, {43, 10}, {33, 10}, {35, 8}, {36, 6}}},
}

func wildLevels(id int) (lo, hi int, ok bool) {
	r, ok := routes[id]
	return r.lo, r.hi, ok && len(wild[id]) > 0
}

var Dex, wild = loadRoster()

func EncounterWeight(route, species int) (weight, total int) {
	for _, entry := range wild[route] {
		total += entry.weight
		if species == entry.species {
			weight += entry.weight
		}
	}
	return weight, total
}

// WildRoutes returns the maps that have wild encounters, in map order.
func WildRoutes() []int {
	routes := make([]int, 0, len(wild))
	for route := range wild {
		routes = append(routes, route)
	}
	slices.Sort(routes)
	return routes
}

// Rarity names the tier of an encounter weight from roster.json.
func Rarity(weight int) string {
	switch {
	case weight <= 6:
		return "rare"
	case weight < 11:
		return "uncommon"
	}
	return "common"
}

func loadRoster() ([]Species, map[int][]encounterSlot) {
	dex := append([]Species(nil), legacyDex[:]...)
	wild := map[int][]encounterSlot{}
	for id, r := range routes {
		wild[id] = slices.Clone(r.slots)
	}
	var rows [][]json.RawMessage
	if err := json.Unmarshal(rosterData, &rows); err != nil {
		panic(err)
	}
	for _, row := range rows {
		if len(row) != 8 {
			panic("invalid species record: expected eight fields")
		}
		var id, route, weight int
		var stats [6]int
		var moves [6]int
		var s Species
		for i, target := range []any{&id, &s.Name, &s.Description, &s.Type, &stats, &moves, &route, &weight} {
			if err := json.Unmarshal(row[i], target); err != nil {
				panic(err)
			}
		}
		if id != len(dex) || weight <= 0 || len(routes[route].slots) == 0 || s.Type >= Element(len(Elements)) {
			panic(fmt.Sprintf("invalid species record %d", id))
		}
		for _, move := range moves {
			if move < 0 || move >= len(Moves) {
				panic(fmt.Sprintf("species %d references unknown move %d", id, move))
			}
		}
		s.HP, s.ATK, s.DEF, s.Speed, s.Catch, s.Curve = stats[0], stats[1], stats[2], stats[3], stats[4], stats[5]
		for i, level := range [...]int{1, 1, 5, 9, 14, 20} {
			s.Lessons = append(s.Lessons, Lesson{Level: level, Move: moves[i]})
		}
		dex = append(dex, s)
		wild[route] = append(wild[route], encounterSlot{id, weight})
	}
	for id, s := range dex {
		if id < len(legacyDex) {
			late := [...]int{15, 25, 35, 18, 12, 27, 24, 34, 37, 43}
			s.Lessons = append(slices.Clone(s.Lessons), Lesson{22, late[id]})
		}
		s.Habitats = nil
		for _, route := range slices.Sorted(maps.Keys(wild)) {
			for _, slot := range wild[route] {
				if slot.species == id && !slices.Contains(s.Habitats, World[route].Name) {
					s.Habitats = append(s.Habitats, World[route].Name)
				}
			}
		}
		dex[id] = s
	}
	return dex, wild
}
