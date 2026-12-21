package client

import (
	"image"
	"math"
)

type mapCamera struct {
	x, y float64
	zoom float64
}

func (c *mapCamera) reset(w, h int) {
	*c = mapCamera{float64(w) / 2, float64(h) / 2, 1}
}

func (c mapCamera) scale(view image.Rectangle, w, h int) float64 {
	return min(float64(view.Dx())/float64(w), float64(view.Dy())/float64(h)) * c.zoom
}

func (c mapCamera) screen(view image.Rectangle, w, h int, x, y float64) (float64, float64) {
	s := c.scale(view, w, h)
	return float64(view.Min.X+view.Max.X)/2 + (x-c.x)*s, float64(view.Min.Y+view.Max.Y)/2 + (y-c.y)*s
}

func (c *mapCamera) clamp(w, h int) {
	if c.zoom == 1 {
		c.reset(w, h)
		return
	}
	c.x = min(float64(w), max(0, c.x))
	c.y = min(float64(h), max(0, c.y))
}

func (c *mapCamera) pan(view image.Rectangle, w, h int, dx, dy float64) {
	s := c.scale(view, w, h)
	c.x -= dx / s
	c.y -= dy / s
	c.clamp(w, h)
}

func (c *mapCamera) magnify(view image.Rectangle, w, h int, at image.Point, factor float64) {
	before := c.scale(view, w, h)
	c.zoom = max(1, min(4, c.zoom*factor))
	after := c.scale(view, w, h)
	c.x += (float64(at.X) - float64(view.Min.X+view.Max.X)/2) * (1/before - 1/after)
	c.y += (float64(at.Y) - float64(view.Min.Y+view.Max.Y)/2) * (1/before - 1/after)
	c.clamp(w, h)
}

func distance(a, b image.Point) float64 { return math.Hypot(float64(a.X-b.X), float64(a.Y-b.Y)) }
