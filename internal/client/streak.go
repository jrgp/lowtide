//go:build js && wasm

package client

import (
	"fmt"
	"image/color"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
)

func (c *client) streakHUD(dst *ebiten.Image) {
	r, _, _, _ := streakGeometry(c.layout)
	c.button(dst, r, "", named("streak"), true, c.streakOpen)
	count := fmt.Sprint(c.streak.Current)
	if c.streak.Current > 999 {
		count = "999+"
	}
	flame, core, text := mist, paper, paper
	if c.streak.PlayedToday {
		flame, core = ember, gold
	}
	if c.streakOpen {
		text = ink
	}
	rows := [][2]int{{4, 1}, {4, 2}, {3, 3}, {1, 6}, {1, 7}, {0, 8}, {0, 8}, {0, 9}, {0, 9}, {1, 7}, {2, 5}}
	x, y := r.Min.X+4, r.Min.Y+(r.Dy()-len(rows))/2
	for row, span := range rows {
		rect(dst, box(x+span[0], y+row, span[1], 1), flame)
	}
	rect(dst, box(x+4, y+6, 1, 2), core)
	rect(dst, box(x+3, y+8, 3, 2), core)
	smallFont.center(dst, box(r.Min.X+14, r.Min.Y, r.Dx()-16, r.Dy()), count, text)
}

func (c *client) streakDetails(dst *ebiten.Image) {
	_, r, close, _ := streakGeometry(c.layout)
	v := c.streak
	rect(dst, c.layout.bounds, color.NRGBA{0, 0, 0, 130})
	panel(dst, r)
	x, y, w := r.Min.X+10, r.Min.Y+9, r.Dx()-20
	titleFont.draw(dst, x, y, "Daily streak", gold)
	y += titleFont.line() + 4
	bodyFont.draw(dst, x, y, bodyFont.fit(fmt.Sprintf("Current: %d  ·  Longest: %d", v.Current, v.Longest), w), paper)
	y += bodyFont.line() + 5
	today, tint := "Play today to continue", mist
	if v.PlayedToday {
		today, tint = "Today counted", leaf
		if v.Current >= v.SnareDay {
			today += " · +1 Snare"
		}
		if v.Current >= v.XPDay && v.XPMultiplier > 1 {
			today += fmt.Sprintf(" · %gx XP", v.XPMultiplier)
		}
	}
	smallFont.draw(dst, x, y, today, tint)
	y += smallFont.line() + 5
	if v.Current < v.SnareDay {
		smallFont.draw(dst, x, y, fmt.Sprintf("Day %d: daily +1 Snare", v.SnareDay), paper)
	} else {
		smallFont.draw(dst, x, y, "Daily +1 Snare continues", paper)
	}
	y += smallFont.line() + 2
	if v.XPMultiplier > 1 {
		xp := fmt.Sprintf("Day %d: %gx monster XP", v.XPDay, v.XPMultiplier)
		if v.Current >= v.XPDay {
			xp = fmt.Sprintf("%gx monster XP continues", v.XPMultiplier)
		}
		smallFont.draw(dst, x, y, xp, paper)
	}
	left := max(time.Duration(0), c.streakReset.Sub(c.now)).Round(time.Second)
	y += smallFont.line() + 6
	smallFont.draw(dst, x, y, fmt.Sprintf("UTC reset in %02d:%02d:%02d", left/time.Hour, left/time.Minute%60, left/time.Second%60), gold)
	c.button(dst, close, "Close", named("streak"), true, true)
}

func (c *client) drawStreakNotice(dst *ebiten.Image) {
	_, _, _, r := streakGeometry(c.layout)
	panel(dst, r)
	smallFont.center(dst, r, c.streakNotice, gold)
}
