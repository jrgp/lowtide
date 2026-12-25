package client

import (
	"image"
	"image/color"
)

// caughtCheck is the pixel-art check on the opponent's battle card for a species the rider
// has caught before. caughtImage outlines it in ink, so it is caughtSize pixels square.
var caughtCheck = [...]string{
	"....#",
	"...##",
	"#.##.",
	"###..",
	".#...",
}

const caughtSize = len(caughtCheck) + 2

// caughtTint is a bright green apart from the HP gauge's and the element colors, outlined
// in the type emblems' ink.
var caughtTint, caughtInk = color.RGBA{112, 224, 96, 255}, color.RGBA{16, 29, 38, 255}

func caughtImage() *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, caughtSize, caughtSize))
	for y, row := range caughtCheck {
		for x, px := range row {
			if px != '#' {
				continue
			}
			for oy := -1; oy <= 1; oy++ {
				for ox := -1; ox <= 1; ox++ {
					if img.NRGBAAt(x+1+ox, y+1+oy).A == 0 {
						img.Set(x+1+ox, y+1+oy, caughtInk)
					}
				}
			}
			img.Set(x+1, y+1, caughtTint)
		}
	}
	return img
}
