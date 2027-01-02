//go:build js && wasm

package client

import (
	"image"
	"image/color"
	"math"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"lowtide/internal/game"
)

// journey is the short introduction a new rider sees once, right after choosing their first
// partner. It lives only in this page: it shows when the state answering this page's own
// starter choice arrives, so riders who already have a partner never see it, and neither
// does a reload. Nothing about it is saved.
type journey struct {
	// pending is whether this page sent a starter choice and awaits the party it brings.
	pending bool
	// at is when the screen appeared, zero while it isn't showing; notice is when the
	// overworld's dialogue line then was said, so a new line closes the screen.
	at, notice time.Time
	skipped    bool
	// cards are the cards drawn once for the layout built, then faded in.
	cards [3]*ebiten.Image
	built layout
}

// The cards fade in one after another after a short pause, all within three seconds.
const (
	journeyDelay   = 300 * time.Millisecond
	journeyStagger = 900 * time.Millisecond
	journeyFade    = 700 * time.Millisecond
)

func (c *client) journeyOn() bool { return !c.journey.at.IsZero() }

// journeyShown is how far card i has faded in, from 0 to 1, easing out.
func (c *client) journeyShown(i int) float64 {
	if c.journey.skipped {
		return 1
	}
	k := float64(c.now.Sub(c.journey.at)-journeyDelay-time.Duration(i)*journeyStagger) / float64(journeyFade)
	k = min(1, max(0, k))
	return 1 - (1-k)*(1-k)
}

func (c *client) journeyDone() bool { return c.journeyShown(len(journeyHeadings)-1) >= 1 }

// beginJourney shows the journey screen when the state just received is the first party,
// brought by this page's starter choice; old is the state before it.
func (c *client) beginJourney(old *game.Player) {
	if !c.journey.pending || len(c.p.Party) == 0 {
		return
	}
	c.journey.pending = false
	if old != nil && len(old.Party) > 0 {
		return
	}
	c.journey.at, c.journey.notice, c.journey.skipped = c.now, c.noticeAt, false
	c.input.reset()
}

func (c *client) endJourney() {
	c.journey.at = time.Time{}
	c.endJourneyCards()
}

// settleJourney closes the journey screen once something else needs the screen: a battle,
// a panel or the map, an invite or trade, a new line of dialogue, the emote menu, the
// streak's details or a lost connection.
func (c *client) settleJourney() {
	if c.journeyOn() && (c.p == nil || len(c.p.Party) == 0 || c.p.Battle != nil || c.panel != "" || c.invite != nil ||
		c.trade != nil || c.emoting || c.streakOpen || len(c.view.steps) != 0 || !c.noticeAt.Equal(c.journey.notice)) {
		c.endJourney()
	}
}

// journeyKeys answers the keyboard on the journey screen: a move key closes it and walks,
// Escape closes it, and Enter, Space or E show every card at once, then start exploring.
// It reports whether it took the key.
func (c *client) journeyKeys(dir int) bool {
	switch {
	case dir >= 0:
		c.endJourney()
	case inpututil.IsKeyJustPressed(ebiten.KeyEscape):
		c.endJourney()
		c.cue("back")
		return true
	case c.input.focus < 0 && (inpututil.IsKeyJustPressed(ebiten.KeyEnter) || inpututil.IsKeyJustPressed(ebiten.KeyNumpadEnter) ||
		inpututil.IsKeyJustPressed(ebiten.KeySpace) || inpututil.IsKeyJustPressed(ebiten.KeyE)):
		c.journeyCommand(named("journey-skip"))
		return true
	}
	return false
}

// journeyCommand answers the journey screen's skip and Start exploring; skipping a screen
// already shown in full starts exploring.
func (c *client) journeyCommand(cmd command) {
	if cmd.name == "journey-skip" && !c.journeyDone() {
		c.journey.skipped = true
		return
	}
	c.endJourney()
	c.input.reset()
	c.cue("select")
}

// journeyScreen draws the journey screen over the menu panel: the title, the cards as they
// fade in and Start exploring. Until every card shows, a tap anywhere below the top bar
// shows them all.
func (c *client) journeyScreen(dst *ebiten.Image) {
	l := c.layout
	g := journeyGeometry(l, uiFonts)
	if dst == nil {
		if !c.journeyDone() {
			c.input.buttons = append(c.input.buttons, button{image.Rect(0, headerHeight, l.bounds.Max.X, l.bounds.Max.Y), named("journey-skip")})
		}
		c.button(nil, g.start, journeyStart, named("journey-start"), true, true)
		return
	}
	rect(dst, image.Rect(0, headerHeight, l.bounds.Max.X, l.bounds.Max.Y), deep)
	panel(dst, l.menu)
	c.harbor(dst, l.menu)
	goldTab(dst, g.title, journeyTitle)
	if c.journey.built != l || c.journey.cards[0] == nil {
		c.endJourneyCards()
		for i, k := range g.cards {
			img := ebiten.NewImage(k.card.Dx(), k.card.Dy())
			c.journeyCard(img, g, k.at(k.card.Min.Mul(-1)), i)
			c.journey.cards[i] = img
		}
		c.journey.built = l
	}
	for i, img := range c.journey.cards {
		k := c.journeyShown(i)
		if k <= 0 {
			continue
		}
		op := &ebiten.DrawImageOptions{}
		r := g.cards[i].card
		op.GeoM.Translate(float64(r.Min.X), float64(r.Min.Y)+math.Round(journeySlide*(1-k)))
		op.ColorScale.ScaleAlpha(float32(k))
		dst.DrawImage(img, op)
	}
	c.button(dst, g.start, journeyStart, named("journey-start"), true, true)
}

func (c *client) endJourneyCards() {
	for i, img := range c.journey.cards {
		if img != nil {
			img.Deallocate()
			c.journey.cards[i] = nil
		}
	}
}

// journeyCard draws card i, laid out at k, on dst: a panel with the icon in a recessed well,
// the heading in gold and the body below it.
func (c *client) journeyCard(dst *ebiten.Image, g journeyLayout, k journeyCard, i int) {
	panel(dst, k.card)
	inset(dst, k.well)
	s := iconSize(journeyIcons[i]).Mul(g.iconScale)
	c.iconScaled(dst, journeyIcons[i], k.well.Min.X+(k.well.Dx()-s.X)/2, k.well.Min.Y+(k.well.Dy()-s.Y)/2, g.iconScale, gold)
	body := bodyFont
	if g.small {
		body = smallFont
	}
	lines := func(t *typeface, r image.Rectangle, lines []string, tint color.RGBA) {
		for j, s := range lines {
			x := r.Min.X
			if g.centered {
				x += (r.Dx() - t.width(s)) / 2
			}
			t.draw(dst, x, r.Min.Y+j*t.line(), s, tint)
		}
	}
	lines(titleFont, k.heading, k.headingLines, gold)
	lines(body, k.body, k.bodyLines, paper)
}
