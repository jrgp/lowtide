//go:build js && wasm

package client

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
	"lowtide/internal/game"
)

type localChart struct {
	id        int
	layer     *ebiten.Image
	landmarks []game.Landmark
}

type atlasView struct {
	data           *game.Atlas
	regional       *ebiten.Image
	local          localChart
	camera         mapCamera
	mode           int
	selection      int
	rider          int64 // The selected rider on the Local map, if any.
	legend         bool
	opened, closed time.Time
	gesture        mapGesture
}

const (
	regionView = iota
	localView
)

func (c *client) openAtlas() {
	if c.p == nil || len(c.p.Party) == 0 || c.p.Battle != nil || c.invite != nil || c.trade != nil || !c.awaiting.IsZero() || len(c.view.steps) != 0 || c.npcDialogueActive() {
		return
	}
	a := &c.atlas
	c.panel = "atlas"
	a.opened, a.closed = c.now, time.Time{}
	a.legend = false
	c.mapMode(regionView)
	c.input.reset()
	c.cue("select")
}

func (c *client) closeAtlas() {
	a := &c.atlas
	if c.panel == "atlas" && a.closed.IsZero() {
		a.closed = c.now
		c.input.reset()
		c.cue("back")
	}
}

const atlasWipe = 145 * time.Millisecond

func (c *client) refreshAtlas() {
	if c.panel != "atlas" {
		return
	}
	a := &c.atlas
	if !a.closed.IsZero() && c.now.Sub(a.closed) >= atlasWipe {
		c.panel = ""
		c.input.reset()
		return
	}
	c.load("atlas-icons.png")
	if a.data == nil {
		c.load("maps/atlas")
	}
	if a.mode == regionView {
		c.load("atlas.png")
	}
	if a.mode == localView && c.p != nil {
		if m, ok := c.maps[c.p.Pos.Map]; ok && (a.local.layer == nil || a.local.id != c.p.Pos.Map) {
			if a.local.layer != nil {
				a.local.layer.Deallocate()
			}
			a.local = localChart{id: c.p.Pos.Map, layer: chartTiles(m)}
			c.mapMode(localView)
		}
		if a.data != nil && a.local.layer != nil && a.local.landmarks == nil {
			a.local.landmarks = a.data.Landmarks(c.maps[a.local.id])
		}
		if _, ok := c.selectedRider(); !ok {
			a.rider = 0
		}
	}
	if a.selection == -1 && a.mode == regionView && a.data != nil && c.p != nil {
		a.selection = a.data.Parents[c.p.Pos.Map]
	}
}

func (c *client) mapMode(mode int) {
	a := &c.atlas
	c.notice = line{}
	a.mode = mode
	a.selection, a.rider = -1, 0
	if mode == regionView && a.data != nil {
		a.selection = a.data.Parents[c.p.Pos.Map]
	}
	w, h := c.chartSize()
	a.camera.reset(w, h)
	a.gesture = mapGesture{}
}

func (c *client) chartSize() (int, int) {
	if c.atlas.mode == localView && c.p != nil {
		if m, ok := c.maps[c.p.Pos.Map]; ok {
			return m.W * 4, m.H * 4
		}
	}
	return game.AtlasW, game.AtlasH
}

func (c *client) chartBox() image.Rectangle {
	return atlasChart(c.layout)
}

func (c *client) chartViewport() image.Rectangle { return c.chartBox().Inset(7) }

func (c *client) chartCenter() {
	a := &c.atlas
	if c.p == nil {
		return
	}
	w, h := c.chartSize()
	x, y := (float64(c.p.Pos.X)+.5)*4, (float64(c.p.Pos.Y)+.5)*4
	if a.mode == regionView {
		if a.data == nil {
			return
		}
		a.selection = a.data.Parents[c.p.Pos.Map]
		d, ok := a.district(a.selection)
		if !ok {
			return
		}
		x, y = float64(d.X), float64(d.Y)
	} else {
		a.selection, a.rider = -1, 0
	}
	a.camera.x, a.camera.y = x, y
	a.camera.zoom = max(a.camera.zoom, 1.5)
	a.camera.clamp(w, h)
}

func (a *atlasView) district(id int) (game.District, bool) {
	if a.data != nil {
		for _, d := range a.data.Districts {
			if d.ID == id {
				return d, true
			}
		}
	}
	return game.District{}, false
}

func (c *client) atlasMenu(dst *ebiten.Image) {
	a := &c.atlas
	r := c.layout.menu.Inset(6)
	panel(dst, c.layout.menu)
	enabled := a.closed.IsZero()
	c.button(dst, box(r.Min.X, r.Min.Y, 60, 22), "Region", named("atlas-region"), enabled, a.mode == regionView)
	c.button(dst, box(r.Min.X+64, r.Min.Y, 56, 22), "Local", named("atlas-local"), enabled, a.mode == localView)
	c.button(dst, box(r.Max.X-51, r.Min.Y, 51, 22), "Close", named("atlas-close"), enabled, false)
	chart := c.chartBox()
	panel(dst, chart)
	if dst == nil && enabled && !a.legend {
		c.input.buttons = append(c.input.buttons, button{chart, named("atlas-map")})
	}
	if dst != nil {
		if a.legend {
			c.drawLegend(dst, chart)
		} else {
			c.drawChart(dst, chart)
		}
	}
	_, selected := a.district(a.selection)
	regional := a.mode == regionView && !a.legend && selected
	flying := regional && c.p.CanFly()
	info, travel := atlasInfoGeometry(r, chart, c.layout.wide, flying)
	c.chartDetails(dst, info)
	if flying {
		c.button(dst, travel, "Fast Travel", action(game.ActTravelMap, a.selection), enabled && c.awaiting.IsZero() && c.wire != nil, true)
	}
	b := atlasTools(r, info, c.layout.wide, flying)
	c.button(dst, b[0], "Center", named("atlas-center"), enabled && !a.legend, false)
	c.button(dst, b[1], "-", named("atlas-minus"), enabled && !a.legend && a.camera.zoom > 1, false)
	c.button(dst, b[2], "+", named("atlas-plus"), enabled && !a.legend && a.camera.zoom < 4, false)
	label := "Legend"
	if a.legend {
		label = "Hide key"
	} else if flying && !c.layout.wide {
		label = "Key"
	}
	c.button(dst, b[3], label, named("atlas-legend"), enabled, a.legend)
}

func (c *client) drawAtlas(dst *ebiten.Image) {
	a := &c.atlas
	fraction := min(1, float64(c.now.Sub(a.opened))/float64(atlasWipe))
	if !a.closed.IsZero() {
		fraction = min(fraction, max(0, 1-float64(c.now.Sub(a.closed))/float64(atlasWipe)))
	}
	r := c.layout.menu
	r.Max.Y = r.Min.Y + int(float64(r.Dy())*fraction)
	if !r.Empty() {
		c.atlasMenu(dst.SubImage(r).(*ebiten.Image))
	}
}

func (c *client) regionalLayer() *ebiten.Image {
	a := &c.atlas
	base := c.images["atlas.png"]
	if a.regional != nil || base == nil || a.data == nil {
		return a.regional
	}
	a.regional = ebiten.NewImage(game.AtlasW, game.AtlasH)
	draw(a.regional, base, 0, 0, 1, 1)
	for _, d := range a.data.Districts {
		for _, id := range d.Links {
			to, ok := a.district(id)
			if !ok || id < d.ID {
				continue
			}
			mid := (d.X + to.X) / 2
			for _, stroke := range []struct {
				width float32
				color color.Color
			}{{5, deep}, {3, gold}} {
				vector.StrokeLine(a.regional, float32(d.X), float32(d.Y), float32(mid), float32(d.Y), stroke.width, stroke.color, false)
				vector.StrokeLine(a.regional, float32(mid), float32(d.Y), float32(mid), float32(to.Y), stroke.width, stroke.color, false)
				vector.StrokeLine(a.regional, float32(mid), float32(to.Y), float32(to.X), float32(to.Y), stroke.width, stroke.color, false)
			}
		}
	}
	return a.regional
}

var chartPalette = [...]color.RGBA{
	{126, 168, 120, 255}, {228, 190, 126, 255}, {240, 214, 161, 255}, {66, 140, 159, 255},
	{93, 149, 104, 255}, {55, 104, 86, 255}, {62, 112, 92, 255}, {118, 96, 79, 255},
	{187, 109, 91, 255}, {209, 149, 109, 255}, {246, 220, 157, 255}, {212, 202, 151, 255},
	{123, 155, 146, 255}, {39, 61, 72, 255}, {198, 122, 105, 255}, {93, 163, 185, 255},
	{109, 165, 118, 255}, {114, 95, 85, 255}, {155, 114, 97, 255}, {139, 177, 114, 255}, {228, 190, 126, 255},
	// Path, Plaza, Deck, the authored decorations from Bench to Hedge, then the clinic and
	// shop furniture: Counter, Shelf, Healer and Bed.
	{214, 184, 132, 255}, {204, 196, 178, 255}, {170, 126, 86, 255}, {150, 112, 82, 255},
	{96, 96, 104, 255}, {120, 168, 196, 255}, {150, 112, 82, 255}, {196, 130, 96, 255},
	{132, 100, 74, 255}, {176, 176, 170, 255}, {150, 112, 82, 255}, {140, 98, 66, 255},
	{170, 120, 90, 255}, {48, 98, 64, 255},
	{132, 92, 62, 255}, {104, 76, 56, 255}, {214, 222, 232, 255}, {232, 232, 238, 255},
}

func chartTiles(m game.Map) *ebiten.Image {
	im := image.NewRGBA(image.Rect(0, 0, m.W*4, m.H*4))
	for y := range m.H {
		for x := range m.W {
			t := m.Tile(x, y)
			bg := chartPalette[t]
			for dy := range 4 {
				for dx := range 4 {
					v := bg
					if (t == game.Surf || t == game.Brush || t == game.Roof) && dy == 1 && dx < 2 {
						v.R = min(255, v.R+20)
						v.G = min(255, v.G+17)
					}
					im.SetRGBA(4*x+dx, 4*y+dy, v)
				}
			}
		}
	}
	return ebiten.NewImageFromImage(im)
}

func (c *client) drawChart(dst *ebiten.Image, chart image.Rectangle) {
	a := &c.atlas
	clip := dst.SubImage(chart.Inset(2)).(*ebiten.Image)
	var layer *ebiten.Image
	if a.mode == regionView {
		layer = c.regionalLayer()
	} else {
		layer = a.local.layer
	}
	if layer == nil || a.data == nil {
		bodyFont.center(dst, chart, "Unfolding the map…", mist)
		return
	}
	w, h := c.chartSize()
	view := c.chartViewport()
	scale := a.camera.scale(view, w, h)
	x, y := a.camera.screen(view, w, h, 0, 0)
	draw(clip, layer, math.Round(x), math.Round(y), scale, scale)
	if a.mode == regionView {
		current := a.data.Parents[c.p.Pos.Map]
		type placed struct {
			box     image.Rectangle
			name    string
			caption color.Color
			rank    int
		}
		var labels []placed
		here := image.Pt(math.MinInt32, 0)
		for _, d := range a.data.Districts {
			sx, sy := a.camera.screen(view, w, h, float64(d.X), float64(d.Y))
			x, y := int(sx), int(sy)
			isTown := d.Heal || d.Shop || d.Badge != 0
			size := 7
			if isTown {
				size = 10
			}
			visited := c.p.Visits&(uint64(1)<<d.ID) != 0
			tint := mist
			if visited {
				tint = gold
			}
			rect(clip, box(x-size/2-1, y-size/2-1, size+2, size+2), ink)
			rect(clip, box(x-size/2, y-size/2, size, size), tint)
			if !visited {
				rect(clip, box(x-size/2+2, y-size/2+2, size-4, size-4), deep)
			}
			if d.Badge > 0 {
				icon := game.MarkGym
				if c.p.Badges[d.Badge-1] {
					icon = game.MarkEarned
				}
				c.mapIcon(clip, icon, x+11, y-4)
			}
			if image.Pt(x, y).In(chart) {
				caption := paper
				if !visited {
					caption = mist
				}
				if d.ID == a.selection {
					caption = gold
				}
				rank := 2
				if d.ID == a.selection || d.ID == current {
					rank = 0
				} else if isTown {
					rank = 1
				}
				labels = append(labels, placed{regionLabel(chart, x, y, d.Name), d.Name, caption, rank})
			}
			if current == d.ID {
				here = image.Pt(x, y-9)
			}
		}
		// Route names give way to the selection, where you are and the towns when they would overlap.
		slices.SortStableFunc(labels, func(a, b placed) int { return a.rank - b.rank })
		var shown []image.Rectangle
		for _, l := range labels {
			if slices.ContainsFunc(shown, l.box.Overlaps) {
				continue
			}
			shown = append(shown, l.box)
			rect(clip, l.box, deep)
			smallFont.draw(clip, l.box.Min.X+2, l.box.Min.Y, l.name, l.caption)
		}
		if here.X != math.MinInt32 {
			c.youAreHere(clip, here.X, here.Y)
		}
	} else {
		for j, l := range a.local.landmarks {
			sx, sy := a.camera.screen(view, w, h, l.X*4, l.Y*4)
			if j == a.selection {
				rect(clip, box(int(sx)-6, int(sy)-6, 12, 12), gold)
			}
			c.mapIcon(clip, l.Icon, int(sx), int(sy))
		}
		for _, r := range c.localRiders() {
			sx, sy := a.camera.screen(view, w, h, (r.X+.5)*4, (r.Y+.5)*4)
			if r.ID == a.rider {
				rect(clip, box(int(sx)-6, int(sy)-6, 12, 12), gold)
			}
			c.mapIcon(clip, game.MarkRider, int(sx), int(sy))
		}
		px, py := a.camera.screen(view, w, h, (float64(c.p.Pos.X)+.5)*4, (float64(c.p.Pos.Y)+.5)*4)
		c.youAreHere(clip, int(px), int(py))
	}
}

func regionLabel(chart image.Rectangle, x, y int, name string) image.Rectangle {
	w := smallFont.width(name) + 4
	x = max(chart.Min.X+2, min(chart.Max.X-w-2, x-w/2))
	return box(x, y+7, w, smallFont.line()+1)
}

func (c *client) mapIcon(dst *ebiten.Image, icon, x, y int) {
	if im := c.images["atlas-icons.png"]; dst != nil && im != nil {
		draw(dst, im.SubImage(image.Rect(icon*10, 0, (icon+1)*10, 10)).(*ebiten.Image), float64(x-5), float64(y-5), 1, 1)
	}
}

func (c *client) youAreHere(dst *ebiten.Image, x, y int) {
	size := 12 + int(c.now.UnixMilli()/165%4)*2
	r := box(x-size/2, y-size/2, size, size)
	vector.StrokeRect(dst, float32(r.Min.X), float32(r.Min.Y), float32(r.Dx()), float32(r.Dy()), 1, paper, false)
	c.mapIcon(dst, game.MarkPlayer, x, y)
}

// chartText is the details panel's title, description and details.
func (c *client) chartText() (title, desc, detail string) {
	a := &c.atlas
	title = "Pocket Atlas"
	if a.legend {
		title = "Map key"
		desc = "Icons mark facilities, exits, other riders and your position."
	} else if a.mode == regionView {
		if d, ok := a.district(a.selection); ok {
			title, desc = d.Name, d.Description+"."
			var facilities, progress []string
			if d.Heal {
				facilities = append(facilities, "Healing")
			}
			if d.Shop {
				facilities = append(facilities, "Shop")
			}
			if d.Badge > 0 {
				facilities = append(facilities, d.Gym)
			}
			if d.Trainer {
				facilities = append(facilities, "Trainer")
			}
			if d.MinLevel > 0 {
				recommend := fmt.Sprintf("Lv %d–%d", d.MinLevel, d.MaxLevel)
				if d.Badge == 0 {
					recommend = "Wild " + recommend
				} else {
					recommend = "Gym " + recommend
				}
				progress = append(progress, recommend)
			}
			if d.Badge > 0 {
				status := "Badge not earned"
				if c.p.Badges[d.Badge-1] {
					status = "Badge earned"
				}
				progress = append(progress, status)
			}
			detail = strings.TrimSpace(strings.Join(facilities, " · ") + "\n" + strings.Join(progress, " · "))
		}
	} else if m, ok := c.maps[c.p.Pos.Map]; ok {
		title = m.Name
		desc = fmt.Sprintf("You are at %d, %d.", c.p.Pos.X, c.p.Pos.Y)
		detail = "Select an icon for details."
		if r, ok := c.selectedRider(); ok {
			title, detail = r.details()
		} else if a.selection >= 0 && a.selection < len(a.local.landmarks) {
			l := a.local.landmarks[a.selection]
			title, detail = l.Label, l.Description
		}
	}
	return title, desc, detail
}

func (c *client) chartDetails(dst *ebiten.Image, r image.Rectangle) {
	a := &c.atlas
	panel(dst, r)
	content := r.Inset(5)
	title, desc, detail := c.chartText()
	titleFont.draw(dst, content.Min.X, content.Min.Y-1, titleFont.fit(title, content.Dx()), gold)
	text := image.Rect(content.Min.X, content.Min.Y+titleFont.line(), content.Max.X, content.Max.Y+2)
	if notice := c.said().text; notice != "" {
		smallFont.paragraph(dst, text, notice, gold, 1000)
		return
	}
	if _, ok := a.district(a.selection); a.mode == regionView && !a.legend && ok {
		if !c.p.CanFly() {
			help := "Needs a Flying monster in your party."
			y := text.Max.Y - smallFont.line()
			smallFont.draw(dst, text.Min.X, y, smallFont.fit(help, text.Dx()), gold)
			text.Max.Y = y
		}
		smallFont.paragraph(dst, text, strings.TrimSpace(desc+"\n"+detail), paper, 1000)
	} else {
		bodyFont.paragraph(dst, text, strings.TrimSpace(desc+"\n"+detail), paper, 1000)
	}
}

func (c *client) drawLegend(dst *ebiten.Image, r image.Rectangle) {
	local := c.atlas.mode == localView
	icons, swatches := legendGeometry(r, local, uiFonts)
	for i, e := range icons {
		c.mapIcon(dst, i, e.mark.X, e.mark.Y)
		bodyFont.center(dst, e.label, e.text, paper)
	}
	colors := []color.Color{gold, mist}
	if local {
		colors = []color.Color{chartPalette[game.Road], chartPalette[game.Lawn], chartPalette[game.Surf], chartPalette[game.Roof]}
	}
	for i, e := range swatches {
		rect(dst, box(e.mark.X-4, e.mark.Y-4, 9, 9), colors[i])
		if !local && i == 1 {
			rect(dst, box(e.mark.X-2, e.mark.Y-2, 5, 5), deep)
		}
		bodyFont.center(dst, e.label, e.text, paper)
	}
}

// localRiders are the other riders marked on the Local map.
func (c *client) localRiders() []chartRider {
	if c.atlas.mode != localView || c.p == nil || c.atlas.local.id != c.p.Pos.Map || c.atlas.local.layer == nil {
		return nil
	}
	return chartRiders(c.actors, c.p.ID, c.atlas.local.id, c.now)
}

func (c *client) selectedRider() (chartRider, bool) {
	if c.atlas.rider != 0 {
		for _, r := range c.localRiders() {
			if r.ID == c.atlas.rider {
				return r, true
			}
		}
	}
	return chartRider{}, false
}
