//go:build js && wasm

package client

import (
	"fmt"
	"image"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	"lowtide/internal/game"
)

func duelHeadline(s *game.DuelSummary) string {
	switch s.Result {
	case game.DuelWon:
		return "You defeated " + s.Opponent + "!"
	case game.DuelLost:
		return s.Opponent + " won the duel."
	}
	return "You and " + s.Opponent + " drew."
}

// duelResultMenu is the results screen after a casual duel: the outcome and what each
// monster earned.
func (c *client) duelResultMenu(dst *ebiten.Image, p *game.Player, r image.Rectangle, y int, working bool) {
	s := c.duelResult
	if s == nil {
		return
	}
	tint := paper
	if s.Result == game.DuelWon {
		tint = gold
	}
	titleFont.draw(dst, r.Min.X, y, titleFont.fit(duelHeadline(s), r.Dx()), tint)
	y += titleFont.line() + 2
	if s.Reason != "" {
		smallFont.draw(dst, r.Min.X, y, smallFont.fit(s.Reason, r.Dx()), mist)
		y += smallFont.line() + 2
	}
	bottom := r.Max.Y - 30
	total := 0
	for _, reward := range s.Rewards {
		total += reward.XP
	}
	if total > 0 {
		bodyFont.draw(dst, r.Min.X, y, fmt.Sprintf("Your team earned %d XP.", total), leaf)
		y += bodyFont.line() + 2
	}
	if len(s.Rewards) == 0 {
		bodyFont.paragraph(dst, box(r.Min.X, y+4, r.Dx(), 3*bodyFont.line()), "No XP this time. Knock out an opposing monster to earn some.", mist, 1000)
	}
	pending := false
	for _, reward := range s.Rewards {
		if y+30 > bottom {
			break
		}
		pending = pending || reward.Pending
		y = c.rewardRow(dst, r, y+2, reward)
	}
	w := (r.Dx() - 8) / 3
	c.button(dst, box(r.Min.X, r.Max.Y-26, w, 26), "Rematch", action(game.ActChallenge, int(s.OpponentID)), working, true)
	_, _, lesson := p.NextLesson()
	c.button(dst, box(r.Min.X+w+4, r.Max.Y-26, w, 26), "Moves", named("lessons"), lesson, pending && lesson)
	c.button(dst, box(r.Max.X-w, r.Max.Y-26, w, 26), "Done", named("back"), true, false)
	if c.notice != "" {
		c.menuNotice(dst, box(r.Min.X, r.Min.Y, r.Dx(), r.Dy()-30))
	}
}

// rewardRow shows one monster's XP, any level gained and any move learned.
func (c *client) rewardRow(dst *ebiten.Image, r image.Rectangle, y int, reward game.DuelReward) int {
	if dst != nil {
		c.beast(dst, reward.Species, float64(r.Min.X), float64(y-4), .43, 0, false)
	}
	name := game.Dex[reward.Species].Name
	bodyFont.draw(dst, r.Min.X+31, y, name, paper)
	xp := fmt.Sprintf("+%d XP", reward.XP)
	bodyFont.draw(dst, r.Max.X-bodyFont.width(xp), y, xp, gold)
	detail := fmt.Sprintf("Lv %d", reward.Level)
	tint := mist
	if reward.Reached > reward.Level {
		detail = fmt.Sprintf("Level up! Lv %d → %d", reward.Level, reward.Reached)
		tint = leaf
	}
	var moves []string
	for _, id := range reward.Learned {
		moves = append(moves, "learned "+game.Moves[id].Name)
	}
	if reward.Pending {
		moves = append(moves, "new move to learn")
	}
	if len(moves) > 0 {
		detail += " · " + strings.Join(moves, ", ")
	}
	smallFont.draw(dst, r.Min.X+31, y+bodyFont.line(), smallFont.fit(detail, r.Dx()-31), tint)
	return y + bodyFont.line() + smallFont.line() + 4
}
