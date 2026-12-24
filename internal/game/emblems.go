package game

import (
	"image"
	"image/color"
)

// ElementColors are the elements' colors wherever the game and its documentation show them.
var ElementColors = [len(Elements)]color.RGBA{
	{231, 138, 108, 255},
	{123, 197, 216, 255},
	{135, 205, 151, 255},
	{170, 201, 188, 255},
	{247, 211, 92, 255},
	{162, 175, 253, 255},
	{154, 218, 237, 255},
	{186, 121, 177, 255},
}

// EmblemSize is the width and height of an element's emblem glyph, about the height of a
// capital letter in the game's fonts. EmblemImage adds a 1-pixel outline around it.
const EmblemSize = 9

// Emblems are the elements' pixel-art type symbols, each a distinct shape so they read
// without color: '#' is the element's color, '-' a darker shade of it, '+' a light
// highlight and 'o' the dark outline color.
var Emblems = [len(Elements)][EmblemSize]string{
	{ // Fire: a flame
		"....#....",
		"....##...",
		"...###...",
		"..####.#.",
		".#######.",
		".###+###.",
		".##+++##.",
		".##+++##.",
		"..#####..",
	},
	{ // Water: a droplet
		"....#....",
		"...###...",
		"...###...",
		"..#####..",
		".##+####.",
		".#+#####.",
		".#+#####.",
		"..#####..",
		"...###...",
	},
	{ // Grass: a leaf with its vein
		".....####",
		"...######",
		"..####-##",
		".####-###",
		".###-####",
		".##-####.",
		".#-####..",
		"..-##....",
		".-.......",
	},
	{ // Normal: a star
		"....#....",
		"....#....",
		"...###...",
		"#########",
		".#######.",
		"..#####..",
		"..##.##..",
		".##...##.",
		".#.....#.",
	},
	{ // Electric: a lightning bolt
		"....####.",
		"...####..",
		"..####...",
		".#######.",
		"...####..",
		"..####...",
		"..##.....",
		".##......",
		".#.......",
	},
	{ // Flying: a feather with a notched vane
		"......##.",
		".....###.",
		"....#-##.",
		"...#-#.#.",
		"..#-###..",
		".#-##.#..",
		".-###....",
		"-........",
		"-........",
	},
	{ // Ice: a snowflake
		"....#....",
		".#..#..#.",
		"..#.#.#..",
		"...###...",
		"####+####",
		"...###...",
		"..#.#.#..",
		".#..#..#.",
		"....#....",
	},
	{ // Poison: a skull
		"..#####..",
		".#######.",
		"#########",
		"#oo###oo#",
		"#oo###oo#",
		"####o####",
		".#######.",
		"..#.#.#..",
		"..#.#.#..",
	},
}

var (
	emblemInk       = color.RGBA{16, 29, 38, 255}
	emblemHighlight = color.RGBA{255, 236, 208, 255}
)

// EmblemImage draws element e's emblem at scale, with a 1-pixel outline in the dark ink
// color so it stands out on light and dark backgrounds alike. Its glyph starts at
// (scale, scale) and the image is (EmblemSize+2)*scale pixels square.
func EmblemImage(e Element, scale int) *image.NRGBA {
	const n = EmblemSize + 2
	img := image.NewNRGBA(image.Rect(0, 0, n*scale, n*scale))
	pixel := func(x, y int, c color.RGBA) {
		for dy := range scale {
			for dx := range scale {
				img.Set(x*scale+dx, y*scale+dy, c)
			}
		}
	}
	tint := ElementColors[e]
	shade := color.RGBA{uint8(int(tint.R) * 5 / 8), uint8(int(tint.G) * 5 / 8), uint8(int(tint.B) * 5 / 8), 255}
	pattern := Emblems[e]
	for y, row := range pattern {
		for x, px := range row {
			if px == '.' {
				continue
			}
			for oy := -1; oy <= 1; oy++ {
				for ox := -1; ox <= 1; ox++ {
					pixel(x+1+ox, y+1+oy, emblemInk)
				}
			}
		}
	}
	for y, row := range pattern {
		for x, px := range row {
			switch px {
			case '#':
				pixel(x+1, y+1, tint)
			case '-':
				pixel(x+1, y+1, shade)
			case '+':
				pixel(x+1, y+1, emblemHighlight)
			case 'o':
				pixel(x+1, y+1, emblemInk)
			}
		}
	}
	return img
}
