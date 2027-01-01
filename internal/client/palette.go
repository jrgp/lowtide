package client

import (
	"image"
	"image/color"
)

// The interface's palette: deep teal surfaces, lighter teal controls, muted gold primary
// actions and warm cream text. Hi and Lo are a surface's lit top edge and shaded lip.
var (
	ink    = color.RGBA{9, 27, 34, 255}
	deep   = color.RGBA{15, 34, 42, 255}
	plate  = color.RGBA{21, 45, 54, 255}
	tile   = color.RGBA{35, 63, 70, 255}
	tileHi = color.RGBA{58, 92, 96, 255}
	tileLo = color.RGBA{19, 39, 46, 255}
	rim    = color.RGBA{60, 88, 90, 255}
	paper  = color.RGBA{248, 227, 194, 255}
	mist   = color.RGBA{160, 188, 178, 255}
	gold   = color.RGBA{227, 175, 104, 255}
	goldHi = color.RGBA{244, 208, 150, 255}
	goldLo = color.RGBA{170, 120, 54, 255}
	leaf   = color.RGBA{135, 205, 151, 255}
	ember  = color.RGBA{231, 138, 108, 255}
	// shade is the translucent dark behind labels over the world, such as nameplates.
	shade = color.NRGBA{9, 27, 34, 200}
)

// tone is how a button looks in one state: its face, lit top edge, shaded lip and text.
type tone struct{ face, hi, lo, text color.RGBA }

var (
	secondaryTone = tone{tile, tileHi, tileLo, paper}
	primaryTone   = tone{gold, goldHi, goldLo, ink}
	pressedTone   = tone{tileLo, tileLo, ink, paper}
	pressedGold   = tone{goldLo, goldLo, goldLo, ink}
	disabledTone  = tone{deep, deep, deep, mist}
)

// buttonTone is the look of a button in a state.
func buttonTone(enabled, primary, pressed bool) tone {
	switch {
	case !enabled:
		return disabledTone
	case pressed && primary:
		return pressedGold
	case pressed:
		return pressedTone
	case primary:
		return primaryTone
	}
	return secondaryTone
}

// Pixel-art icons, by name: '#' is drawn in the color asked for, and the other letters in
// fixed colors: g gold, o dark gold, p cream, x ember, i ink and m mist.
var icons = map[string][]string{
	// interact is a hand pointing at what's in front of the rider.
	"interact": {
		"...##.......",
		"..#pp#......",
		"..#pp#......",
		"..#pp####...",
		"..#pp#pp###.",
		"###pp#pp#pp#",
		"#p#pppppppp#",
		"#pppppppppp#",
		"#pppppppppp#",
		".#pppppppp#.",
		"..#pppppp#..",
		"..########..",
	},
	// emote is drawn at twice the pixel size, as chunky as the Emote button's label: a speech
	// bubble with a heart.
	"emote": {
		".#######.",
		"#ppxpxpp#",
		"#ppxxxpp#",
		"#pppxppp#",
		".#####p#.",
		"......##.",
	},
	"party": {
		"..gg.......gg..",
		".gggg.....gggg.",
		".gggg.ggg.gggg.",
		"..gg.ggggg.gg..",
		".....ggggg.....",
		".ggg..ggg..ggg.",
		"ggggg.....ggggg",
		"gggg.ggggg.gggg",
		"ggg.ggggggg.ggg",
		"ggg.ggggggg.ggg",
		"....ggggggg....",
		"....ooooooo....",
	},
	"bag": {
		".....ooooo.....",
		"....o.....o....",
		"....o.....o....",
		".ggggggggggggg.",
		"ggggggggggggggg",
		"gggggoooooggggg",
		"oooooogpgoooooo",
		"gggggoooooggggg",
		"ggggggggggggggg",
		"ggggggggggggggg",
		"ggggggggggggggg",
		".ooooooooooooo.",
	},
	"menu": {
		"##############",
		"##############",
		"..............",
		"..............",
		"..............",
		"##############",
		"##############",
		"..............",
		"..............",
		"..............",
		"##############",
		"##############",
	},
	"map": {
		"####....####",
		"#..######..#",
		"#.g#....#xx#",
		"#g.#....#xx#",
		"#..#....#..#",
		"#g.#g..g#g.#",
		"#..#.gg.#..#",
		"#..#....#..#",
		"####....####",
		"...######...",
	},
	"gear": {
		"....###....",
		".##.###.##.",
		".#########.",
		"..###.###..",
		"####...####",
		"###.....###",
		"####...####",
		"..###.###..",
		".#########.",
		".##.###.##.",
		"....###....",
	},
	"sound": {
		".....#......",
		"....##...#..",
		"...###....#.",
		"######.#...#",
		"######..#..#",
		"######..#..#",
		"######..#..#",
		"######.#...#",
		"...###....#.",
		"....##...#..",
		".....#......",
	},
	"muted": {
		".....#......",
		"....##......",
		"...###......",
		"######.x...x",
		"######..x.x.",
		"######...x..",
		"######..x.x.",
		"######.x...x",
		"...###......",
		"....##......",
		".....#......",
	},
	"flame": {
		"....x....",
		"....xx...",
		"...xxx...",
		".x.xxxx..",
		".xxxxxxx.",
		"xxxxgxxx.",
		"xxxggxxxx",
		"xxxgggxxx",
		"xxggpggxx",
		".xggpggx.",
		"..xgggx..",
	},
	"ember": {
		"....#....",
		"....##...",
		"...###...",
		".#.####..",
		".#######.",
		"####m###.",
		"###mm####",
		"###mmm###",
		"##mmpmm##",
		".#mmpmm#.",
		"..#mmm#..",
	},
	"heal": {
		"...###...",
		"...#p#...",
		"...#p#...",
		"####p####",
		"#ppppppp#",
		"####p####",
		"...#p#...",
		"...#p#...",
		"...###...",
	},
	"trade": {
		"......#....",
		"......##...",
		"#########..",
		"......##...",
		"......#....",
		"...........",
		"....#......",
		"...##......",
		"..#########",
		"...##......",
		"....#......",
	},
	"duel": {
		"#.........#",
		".#.......#.",
		"..#.....#..",
		"...#...#...",
		"....#.#....",
		".....#.....",
		"....#.#....",
		".###...###.",
		"..#.....#..",
		".#.......#.",
		"#.........#",
	},
	// collection is a monster's face, for the species a rider has caught.
	"collection": {
		".##......##.",
		"####....####",
		"############",
		"############",
		"##ii####ii##",
		"##ii####ii##",
		"############",
		"####iiii####",
		".##########.",
		"..########..",
		".##......##.",
		".##......##.",
	},
	// spark is a four-pointed sparkle, for moves.
	"spark": {
		".....#.....",
		".....#.....",
		"....###....",
		"....###....",
		"..#######..",
		"###########",
		"..#######..",
		"....###....",
		"....###....",
		".....#.....",
		".....#.....",
	},
	// book is an open book, for the guide.
	"book": {
		".###.....###.",
		"#...##.##...#",
		"#.##..#..##.#",
		"#.....#.....#",
		"#.##..#..##.#",
		"#.....#.....#",
		"#.##..#..##.#",
		"#.....#.....#",
		"####..#..####",
		"....#####....",
	},
	// badge is a medal on a ribbon, for gym badges.
	"badge": {
		"###.....###",
		".###...###.",
		"..###.###..",
		"...#####...",
		"..#######..",
		".##.....##.",
		".#..###..#.",
		".#.#####.#.",
		".#..###..#.",
		".##.....##.",
		"..#######..",
	},
	// trophy is a cup, for duel victories.
	"trophy": {
		".#########.",
		"##.#####.##",
		"#..#####..#",
		"#..#####..#",
		".#.#####.#.",
		"..#######..",
		"...#####...",
		".....#.....",
		"....###....",
		"..#######..",
		"..#######..",
	},
	"travel": {
		"...###...",
		"..#####..",
		".##...##.",
		".##...##.",
		".#######.",
		"..#####..",
		"...###...",
		"....#....",
	},
	"back": {
		"....#",
		"...##",
		"..##.",
		".##..",
		"##...",
		".##..",
		"..##.",
		"...##",
		"....#",
	},
	"close": {
		"##...##",
		".##.##.",
		"..###..",
		"..###..",
		".##.##.",
		"##...##",
	},
	"confirm": {
		"......##",
		".....##.",
		"##..##..",
		".####...",
		"..##....",
	},
	"down": {
		"#.....#",
		"##...##",
		".##.##.",
		"..###..",
		"...#...",
	},
	"up": {
		"...#...",
		"..###..",
		".##.##.",
		"##...##",
		"#.....#",
	},
}

// wordmark is the top bar's LOWTIDE: a chunky slab-serif drawn on the pixel grid.
var wordmark = joinGlyphs(
	[]string{"#####..", ".##....", ".##....", ".##....", ".##....", ".##....", ".##...#", ".##...#", "#######"},
	[]string{"..####..", ".##..##.", "##....##", "##....##", "##....##", "##....##", "##....##", ".##..##.", "..####.."},
	[]string{"###....###", ".##....##.", ".##....##.", ".##.##.##.", ".##.##.##.", ".##.##.##.", ".########.", ".###..###.", ".##....##."},
	[]string{"########", "#..##..#", "...##...", "...##...", "...##...", "...##...", "...##...", "...##...", "..####.."},
	[]string{"####", ".##.", ".##.", ".##.", ".##.", ".##.", ".##.", ".##.", "####"},
	[]string{"######..", ".##..##.", ".##...##", ".##...##", ".##...##", ".##...##", ".##...##", ".##..##.", "######.."},
	[]string{"#######", ".##...#", ".##....", ".##.#..", ".####..", ".##.#..", ".##....", ".##...#", "#######"},
)

func joinGlyphs(glyphs ...[]string) []string {
	rows := make([]string, len(glyphs[0]))
	for i, g := range glyphs {
		for row := range rows {
			if i > 0 {
				rows[row] += "."
			}
			rows[row] += g[row]
		}
	}
	return rows
}

// labelIcons gives buttons with these labels an icon beside the label when there's room.
var labelIcons = map[string]string{
	"Back": "back", "Close": "close", "Cancel": "close", "Decline": "close",
	"Cancel challenge": "close", "Cancel offer": "close", "Done": "confirm", "Confirm trade": "confirm",
	"Accept duel": "duel", "Offer to Duel": "duel", "Rematch": "duel",
	"Accept trade": "trade", "Offer to Trade": "trade", "Tonic": "heal", "Buff Tonic": "heal",
	"Cordial": "heal", useLabel: "heal",
	"Fast Travel": "travel", "Fast Travel to Player": "travel",
}

// iconRows is the named icon's pixels; "wordmark" is the LOWTIDE wordmark.
func iconRows(name string) []string {
	if name == "wordmark" {
		return wordmark
	}
	return icons[name]
}

// iconScale is how many UI pixels across each of an icon's pixels covers: 1 unless listed.
var iconScale = map[string]int{"emote": 2}

// iconSize is the size in UI pixels of the named icon.
func iconSize(name string) image.Point {
	rows := iconRows(name)
	if len(rows) == 0 {
		return image.Point{}
	}
	k := max(1, iconScale[name])
	return image.Pt(k*len(rows[0]), k*len(rows))
}

func iconImage(rows []string, fg color.RGBA) *image.RGBA {
	w := 0
	for _, r := range rows {
		w = max(w, len(r))
	}
	img := image.NewRGBA(image.Rect(0, 0, w, len(rows)))
	fixed := map[byte]color.RGBA{'#': fg, 'g': gold, 'o': goldLo, 'p': paper, 'x': ember, 'i': ink, 'm': mist}
	for y, r := range rows {
		for x := range len(r) {
			if tint, ok := fixed[r[x]]; ok {
				img.SetRGBA(x, y, tint)
			}
		}
	}
	return img
}
