package client

import (
	"image"
	"testing"

	"github.com/stretchr/testify/assert"

	"lowtide/internal/game"
)

func TestPressStartsOnlyOnAButtonThePlayerSaw(t *testing.T) {
	r := box(10, 10, 100, 30)
	skip := button{r, named("skip")}
	fight := button{r, action(game.ActAttack, 0)}
	run := button{box(10, 50, 100, 30), action(game.ActFlee, 0)}
	pt := image.Pt(20, 20)

	// A message read on by itself between the frame on screen and the press: the move that
	// took Continue's place, and a button where there was none, don't start the press.
	assert.Equal(t, button{}, pressTarget([]button{skip}, []button{fight, run}, pt))
	assert.Equal(t, button{}, pressTarget(nil, []button{fight, run}, image.Pt(20, 60)))

	// Once the menu is on screen, it is pressed as usual.
	menu := []button{fight, run}
	assert.Equal(t, fight, pressTarget(menu, menu, pt))
	assert.Equal(t, run, pressTarget(menu, menu, image.Pt(20, 60)))
	assert.Equal(t, button{}, pressTarget(menu, menu, image.Pt(200, 200)))
	// Buttons elsewhere changing don't matter.
	assert.Equal(t, fight, pressTarget([]button{fight}, menu, pt))
}

func TestHeldPressOutlastsOnlyItsButton(t *testing.T) {
	fight := button{box(10, 10, 100, 30), action(game.ActAttack, 0)}
	skip := button{box(10, 10, 100, 30), named("skip")}
	assert.True(t, outlasts(fight, []button{skip, fight}))
	assert.False(t, outlasts(fight, []button{skip}), "the turn's messages replaced the menu")
	moved := button{fight.box.Add(image.Pt(0, 1)), fight.command}
	assert.False(t, outlasts(fight, []button{moved}))
}
