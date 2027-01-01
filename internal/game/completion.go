package game

// VictoryGoal is how many duel wins complete the Player victories category.
const VictoryGoal = 5

// Tally is progress toward a goal: Count out of Total.
type Tally struct{ Count, Total int }

// Completion is a rider's progress through the game in four categories, with the overall
// percentage. See Player.Completion.
type Completion struct {
	Caught, Gyms, Areas, Victories Tally
	Percent                        int
}

// Tallies lists the categories in the order the Menu shows them.
func (c Completion) Tallies() [4]Tally { return [4]Tally{c.Caught, c.Gyms, c.Areas, c.Victories} }

// Completion works out the rider's progress from their saved state; nothing about it is
// stored. The categories are:
//
//   - Caught: distinct species ever caught (Caught, CaughtHigh) out of every species in Dex.
//   - Gyms: badges earned out of every gym (BadgeNames).
//   - Areas: atlas districts visited (Visits) out of every district, as the map shows them.
//   - Victories: lifetime duel wins (DuelWins) toward VictoryGoal; the count stops at the goal.
//
// Percent is the mean of the four categories' fractions, each at most 1, rounded down to
// a whole percent, so it is 100 only when every category is complete.
func (p Player) Completion() Completion {
	c := Completion{Gyms: Tally{Total: len(BadgeNames)}, Victories: Tally{min(max(p.DuelWins, 0), VictoryGoal), VictoryGoal}}
	for species := range Dex {
		c.Caught.Total++
		if p.CaughtSpecies(species) {
			c.Caught.Count++
		}
	}
	for _, won := range p.Badges {
		if won {
			c.Gyms.Count++
		}
	}
	for id, m := range World {
		if id < 64 && m.Region != nil {
			c.Areas.Total++
			if p.Visits&(uint64(1)<<id) != 0 {
				c.Areas.Count++
			}
		}
	}
	// Exact integer arithmetic: the fractions over the product of the totals.
	product, sum := 1, 0
	for _, t := range c.Tallies() {
		product *= max(t.Total, 1)
	}
	for _, t := range c.Tallies() {
		if t.Total > 0 {
			sum += min(t.Count, t.Total) * (product / t.Total)
		}
	}
	c.Percent = 100 * sum / (len(c.Tallies()) * product)
	return c
}
