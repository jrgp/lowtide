// Command contentreport prints Lowtide's roster, learnsets, encounter odds and moves.
package main

import (
	"fmt"
	"strings"

	"lowtide/internal/game"
)

func main() {
	fmt.Printf("# Lowtide content report\n\n%d species, %d moves. Percentages are conditional on getting a wild encounter (19%% per eligible step).\n\n", len(game.Dex), len(game.Moves))
	fmt.Println("| ID | Species | Element | HP/Atk/Def/Speed | Learnset (level) | Route odds |")
	fmt.Println("|---:|---|---|---|---|---|")
	for i, s := range game.Dex {
		var lessons, habitats []string
		for _, lesson := range s.Lessons {
			lessons = append(lessons, fmt.Sprintf("%s (%d)", game.Moves[lesson.Move].Name, lesson.Level))
		}
		for _, route := range []int{1, 3, 5} {
			n, total := game.EncounterWeight(route, i)
			if n != 0 {
				rarity := "common"
				if n <= 6 {
					rarity = "rare"
				} else if n < 11 {
					rarity = "uncommon"
				}
				habitats = append(habitats, fmt.Sprintf("%s %.1f%% (%s)", game.World[route].Name, 100*float64(n)/float64(total), rarity))
			}
		}
		fmt.Printf("| %d | %s | %s | %d/%d/%d/%d | %s | %s |\n",
			i, s.Name, game.Elements[s.Type], s.HP, s.ATK, s.DEF, s.Speed, strings.Join(lessons, ", "), strings.Join(habitats, ", "))
	}
	fmt.Println("\n| ID | Move | Element | Power | Aim | PP | Description |")
	fmt.Println("|---:|---|---|---:|---:|---:|---|")
	for i, m := range game.Moves {
		fmt.Printf("| %d | %s | %s | %d | %d | %d | %s |\n", i, m.Name, game.Elements[m.Type], m.Power, m.Aim, m.PP, m.Description)
	}
}
