//go:build js && wasm

package client

import (
	"image"
	"math"
	"slices"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

type mapFinger struct {
	order int
	at    image.Point
}

type mapGesture struct {
	last    [2]mapFinger
	count   int
	dragged bool
}

func (c *client) atlasPointer() {
	a, i := &c.atlas, &c.input
	if c.panel != "atlas" || a.legend || !a.closed.IsZero() {
		return
	}
	chart := c.chartViewport()
	w, h := c.chartSize()
	var fingers [2]mapFinger
	n := 0
	for _, id := range i.touchIDs {
		if p := i.touches[id]; p.name == "atlas-map" {
			x, y := c.touchAt(id)
			finger := mapFinger{p.order, image.Pt(x, y)}
			if n < 2 {
				fingers[n] = finger
				n++
			} else if largest := max(fingers[0].order, fingers[1].order); p.order < largest {
				at := 0
				if fingers[1].order == largest {
					at = 1
				}
				fingers[at] = finger
			}
		}
	}
	x, y := c.cursor()
	point := image.Pt(x, y)
	if n == 0 && i.mouse.name == "atlas-map" && ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft) {
		fingers[0] = mapFinger{i.mouse.order, point}
		n = 1
	}
	if n == 2 && fingers[0].order > fingers[1].order {
		fingers[0], fingers[1] = fingers[1], fingers[0]
	}
	g := &a.gesture
	switch n {
	case 1:
		if g.count == 0 {
			g.dragged = false
		}
		if g.count == 1 && g.last[0].order == fingers[0].order {
			delta := fingers[0].at.Sub(g.last[0].at)
			if g.dragged || distance(fingers[0].at, g.last[0].at) >= 3 {
				g.dragged = true
				a.camera.pan(chart, w, h, float64(delta.X), float64(delta.Y))
			} else {
				fingers[0].at = g.last[0].at
			}
		}
	case 2:
		g.dragged = true
		if g.count == 2 && fingers[0].order == g.last[0].order && fingers[1].order == g.last[1].order {
			old := g.last[0].at.Add(g.last[1].at).Div(2)
			next := fingers[0].at.Add(fingers[1].at).Div(2)
			if d := distance(g.last[0].at, g.last[1].at); d >= 4 {
				a.camera.magnify(chart, w, h, old, distance(fingers[0].at, fingers[1].at)/d)
			}
			delta := next.Sub(old)
			a.camera.pan(chart, w, h, float64(delta.X), float64(delta.Y))
		}
	}
	g.last, g.count = fingers, n
	if _, scroll := ebiten.Wheel(); scroll != 0 && point.In(c.chartBox()) {
		a.camera.magnify(chart, w, h, point, math.Pow(1.19, max(-4, min(4, scroll))))
	}
}

func (c *client) atlasTap(at image.Point) {
	a := &c.atlas
	if a.gesture.dragged || a.data == nil || a.legend || !at.In(c.chartBox()) {
		return
	}
	chart := c.chartBox()
	view := c.chartViewport()
	w, h := c.chartSize()
	best := 17.0
	selected := -1
	consider := func(id int, x, y float64, label string) {
		sx, sy := a.camera.screen(view, w, h, x, y)
		p := image.Pt(int(sx), int(sy))
		d := distance(at, p)
		if label != "" && p.In(chart) && at.In(regionLabel(chart, p.X, p.Y, label)) {
			d = min(d, 6)
		}
		if d < best {
			best, selected = d, id
		}
	}
	riders := c.localRiders()
	if a.mode == regionView {
		for _, d := range a.data.Districts {
			consider(d.ID, float64(d.X), float64(d.Y), d.Name)
		}
	} else {
		for j, l := range a.local.landmarks {
			consider(j, l.X*4, l.Y*4, "")
		}
		for j, r := range riders {
			consider(len(a.local.landmarks)+j, (r.X+.5)*4, (r.Y+.5)*4, "")
		}
	}
	if selected >= 0 {
		rider := int64(0)
		if a.mode == localView {
			selected, rider = c.localPick(selected, riders)
		}
		if selected != a.selection || rider != a.rider {
			c.notice = line{}
		}
		a.selection, a.rider = selected, rider
		c.cue("select")
	}
}

func (c *client) atlasKey(dir int) bool {
	a := &c.atlas
	if c.panel != "atlas" || a.legend || !a.closed.IsZero() {
		return false
	}
	switch {
	case inpututil.IsKeyJustPressed(ebiten.KeyC):
		c.chartCenter()
		return true
	case inpututil.IsKeyJustPressed(ebiten.KeyEqual), inpututil.IsKeyJustPressed(ebiten.KeyNumpadAdd):
		c.atlasCommand("atlas-plus")
		return true
	case inpututil.IsKeyJustPressed(ebiten.KeyMinus), inpututil.IsKeyJustPressed(ebiten.KeyNumpadSubtract):
		c.atlasCommand("atlas-minus")
		return true
	}
	if dir < 0 || c.input.blockKeys {
		return false
	}
	view := c.chartViewport()
	w, h := c.chartSize()
	if a.camera.zoom > 1 && !ebiten.IsKeyPressed(ebiten.KeyAlt) {
		d := [4]image.Point{{0, -3}, {3, 0}, {-3, 0}, {0, 3}}[dir]
		a.camera.pan(view, w, h, float64(d.X), float64(d.Y))
		return true
	}
	keys := moveKeys[dir]
	if !inpututil.IsKeyJustPressed(keys[0]) && !inpututil.IsKeyJustPressed(keys[1]) {
		return true
	}
	delta := 1
	if dir == 1 || dir == 3 {
		delta = -1
	}
	if a.mode == regionView && a.data != nil {
		for i, d := range a.data.Districts {
			if d.ID == a.selection {
				n := len(a.data.Districts)
				a.selection = a.data.Districts[(i+delta+n)%n].ID
				c.notice = line{}
				break
			}
		}
	} else if riders := c.localRiders(); len(a.local.landmarks)+len(riders) > 0 {
		// Landmarks, then the riders on the map, take turns.
		n, at := len(a.local.landmarks)+len(riders), a.selection
		if a.rider != 0 {
			at = len(a.local.landmarks) + slices.IndexFunc(riders, func(r chartRider) bool { return r.ID == a.rider })
		}
		if at < 0 && delta < 0 {
			at = 0
		}
		a.selection, a.rider = c.localPick((at+delta+n)%n, riders)
	}
	return true
}

// localPick is the Local map's selection for an index into its landmarks followed by riders:
// a landmark's index, or -1 and the rider's ID.
func (c *client) localPick(i int, riders []chartRider) (int, int64) {
	if n := len(c.atlas.local.landmarks); i >= n {
		return -1, riders[i-n].ID
	}
	return i, 0
}

func (c *client) atlasCommand(name string) {
	a := &c.atlas
	if c.panel != "atlas" || !a.closed.IsZero() {
		return
	}
	switch name {
	case "atlas-close":
		c.closeAtlas()
	case "atlas-region":
		c.mapMode(regionView)
	case "atlas-local":
		c.mapMode(localView)
	case "atlas-center":
		c.chartCenter()
	case "atlas-legend":
		a.legend = !a.legend
	case "atlas-plus", "atlas-minus":
		w, h := c.chartSize()
		view := c.chartViewport()
		factor := 1.4
		if name == "atlas-minus" {
			factor = 1 / factor
		}
		a.camera.magnify(view, w, h, view.Min.Add(view.Max).Div(2), factor)
	}
}
