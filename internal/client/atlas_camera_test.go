package client

import (
	"image"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAtlasCameraKeepsZoomAnchorAndClampsDrag(t *testing.T) {
	bounds := image.Rect(10, 20, 210, 180)
	const w, h = 200, 160
	var camera mapCamera
	camera.reset(w, h)
	assert.Equal(t, 1.0, camera.scale(bounds, w, h))
	x, y := camera.screen(bounds, w, h, 120, 90)
	camera.magnify(bounds, w, h, image.Pt(int(x), int(y)), 2)
	xx, yy := camera.screen(bounds, w, h, 120, 90)
	assert.Equal(t, x, xx)
	assert.Equal(t, y, yy)
	camera.pan(bounds, w, h, -400, -400)
	assert.Equal(t, 200.0, camera.x)
	assert.Equal(t, 160.0, camera.y)
	camera.magnify(bounds, w, h, bounds.Min, .1)
	assert.Equal(t, 1.0, camera.zoom)
	assert.Equal(t, 100.0, camera.x)
	assert.Equal(t, 80.0, camera.y)
}
