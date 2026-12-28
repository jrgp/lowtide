//go:build js && wasm

package client

import (
	"fmt"
	"image"
	"image/color"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
)

func (c *client) streakHUD(dst *ebiten.Image) {
	r := c.headerLayout().streak
	cmd := named("streak")
	pressed, ok := c.flat(dst, r, cmd, true)
	if !ok {
		return
	}
	if c.streakOpen && !pressed {
		rounded(dst, r, tile)
	}
	flame := "ember"
	if c.streak.PlayedToday {
		flame = "flame"
	}
	s := iconSize(flame)
	y := r.Min.Y + (r.Dy()-s.Y)/2
	if pressed {
		y, r = y+1, r.Add(image.Pt(0, 1))
	}
	c.icon(dst, flame, r.Min.X+2, y, mist)
	smallFont.draw(dst, r.Min.X+2+s.X+3, smallFont.capTop(r), streakCount(c.streak.Current), paper)
}

func (c *client) streakDetails(dst *ebiten.Image) {
	r, close, _ := streakGeometry(c.layout)
	v := c.streak
	rect(dst, c.layout.bounds, color.NRGBA{0, 0, 0, 130})
	panel(dst, r)
	x, y, w := r.Min.X+10, r.Min.Y+9, r.Dx()-20
	c.icon(dst, "flame", x, y+1, gold)
	titleFont.draw(dst, x+iconSize("flame").X+4, y, "Daily streak", gold)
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
	_, _, r := streakGeometry(c.layout)
	noticePanel(dst, r)
	smallFont.center(dst, r, c.streakNotice, gold)
}
