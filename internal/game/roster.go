package game

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
)

//go:embed roster.json
var rosterData []byte

type encounterSlot struct{ species, weight int }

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
	wild := map[int][]encounterSlot{
		1: {{9, 19}, {5, 10}, {0, 7}, {1, 7}, {2, 7}},
		3: {{5, 9}, {6, 8}, {7, 9}, {8, 8}, {1, 7}, {2, 7}},
		5: {{3, 10}, {4, 10}, {7, 10}, {9, 10}, {0, 8}},
	}
	var rows [][]json.RawMessage
	if err := json.Unmarshal(rosterData, &rows); err != nil {
		panic(err)
	}
	for _, row := range rows {
		var id, route, weight int
		var stats [6]int
		var moves [6]int
		var s Species
		for i, target := range []any{&id, &s.Name, &s.Description, &s.Type, &stats, &moves, &route, &weight} {
			if err := json.Unmarshal(row[i], target); err != nil {
				panic(err)
			}
		}
		if id != len(dex) || weight <= 0 || route != 1 && route != 3 && route != 5 {
			panic(fmt.Sprintf("invalid species record %d", id))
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
		for i, name := range [...]string{"Sunline", "Sawgrass", "Red Grade"} {
			for _, slot := range wild[1+i*2] {
				if slot.species == id {
					s.Habitats = append(s.Habitats, name)
				}
			}
		}
		dex[id] = s
	}
	return dex, wild
}
