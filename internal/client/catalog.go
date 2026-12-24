//go:build js && wasm

package client

import (
	"fmt"
	"image"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	"lowtide/internal/game"
)

func (c *client) catalog(dst *ebiten.Image, p *game.Player, r image.Rectangle, y int) {
	smallFont.draw(dst, r.Min.X, y, fmt.Sprintf("Collected %d / %d", p.CollectionCount(), len(game.Dex)), mist)
	y += 27
	columns, rows := 5, 2
	w := (r.Dx() - 4*(columns-1)) / columns
	page := min(c.page, (len(game.Dex)-1)/(columns*rows))
	first := page * columns * rows
	for i := first; i < min(first+columns*rows, len(game.Dex)); i++ {
		j := i - first
		label := fmt.Sprintf("%02d", i+1)
		if p.CaughtSpecies(i) {
			label += "+"
		} else if p.SeenSpecies(i) {
			label += "?"
		}
		c.button(dst, box(r.Min.X+j%columns*(w+4), y+j/columns*24, w, 22),
			label, choice("select", i), true, i == c.selected)
	}
	c.button(dst, box(r.Max.X-96, r.Min.Y+31, 45, 22), "Prev", choice("page", page-1), page > 0, false)
	c.button(dst, box(r.Max.X-45, r.Min.Y+31, 45, 22), "Next", choice("page", page+1), first+columns*rows < len(game.Dex), false)
	i := c.selected
	if i < first || i >= min(first+columns*rows, len(game.Dex)) {
		i = first
	}
	y += 52
	if !p.SeenSpecies(i) {
		titleFont.draw(dst, r.Min.X, y, fmt.Sprintf("No. %02d · Unseen", i+1), paper)
		return
	}
	s := game.Dex[i]
	status := "Seen"
	if p.CaughtSpecies(i) {
		status = "Caught"
	}
	if dst != nil {
		c.beast(dst, i, float64(r.Max.X-52), float64(y-3), .8, 0, false)
	}
	titleFont.draw(dst, r.Min.X, y, s.Name, paper)
	c.typeLabel(dst, smallFont, r.Min.X, y+16, s.Type, game.Elements[s.Type]+" · "+status, elemental(s.Type))
	bodyFont.paragraph(dst, box(r.Min.X, y+33, r.Dx()-52, max(0, r.Max.Y-y-32)), s.Description, mist, 1000)
	if p.CaughtSpecies(i) && r.Max.Y-y >= 65 {
		smallFont.draw(dst, r.Min.X, r.Max.Y-13, smallFont.fit(strings.Join(s.Habitats, " · "), r.Dx()), mist)
	}
}

func (c *client) lessons(dst *ebiten.Image, p *game.Player, r image.Rectangle, y int, working bool) {
	monster, id, ok := p.NextLesson()
	if !ok {
		bodyFont.draw(dst, r.Min.X, y, "No moves waiting to be learned.", mist)
		return
	}
	m := game.Moves[id]
	titleFont.draw(dst, r.Min.X, y, game.Dex[monster.Species].Name+" can learn "+m.Name, gold)
	c.bodyMoveDetails(dst, r, y+17, m)
	y += 45
	for i, old := range monster.Moves() {
		c.button(dst, box(r.Min.X, y+i*24, r.Dx(), 22), "Replace "+game.Moves[old].Name, action(game.ActLearn, i), working, false)
	}
	c.button(dst, box(r.Max.X-100, y+99, 100, 25), "Decline", action(game.ActLearn, 4), working, false)
}

func (c *client) bodyMoveDetails(dst *ebiten.Image, r image.Rectangle, y int, m game.Move) {
	c.emblem(dst, m.Type, r.Min.X, y+smallFont.ascent+1-emblemBox)
	indent := emblemBox + emblemGap
	smallFont.paragraph(dst, box(r.Min.X+indent, y, r.Dx()-indent, 2*smallFont.line()),
		fmt.Sprintf("%s · %d PP · %s", game.Elements[m.Type], m.PP, m.Description), elemental(m.Type), 1000)
}
