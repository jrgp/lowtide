package client

import (
	"fmt"
	"image"
	"math"
	"slices"
	"strings"
	"time"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
	"lowtide/internal/scenery"
)

// Layout is computed here, without Ebitengine, so tests can check it with the real fonts.
// Rectangles are in UI pixels, which the game scales by uiScale.

type layout struct {
	bounds, scene, dialogue, controls, menu image.Rectangle
	// view is the overworld's viewport. In portrait it is the scene and the dialogue box's
	// room below it, which the dialogue box covers only while it has something to say;
	// battles keep to the scene.
	view image.Rectangle
	wide bool
	// compact hides the D-pad behind a toolbar of the overworld actions and gives the
	// space to the scene, so more of the map is visible at the same pixel scale.
	compact bool
}

func box(x, y, w, h int) image.Rectangle { return image.Rect(x, y, x+w, y+h) }

// buttonPad is the space a button's frame and fill leave on each side of its label.
const buttonPad = 4

// labelRoom is the width a button leaves for its label.
func labelRoom(r image.Rectangle) int { return r.Dx() - 2*buttonPad }

// iconLabelLayout is where a button's icon and label go. The label is in the title font, or
// the small font when only that fits below the icon.
type iconLabelLayout struct {
	icon, label image.Rectangle
	small       bool
}

// iconGap is the space between an icon and its label.
const iconGap = 3

// iconLabelGeometry places an icon of size s and a label inside a button's content
// rectangle r: the icon above the label in a squarish button, beside it in a wide one, and
// otherwise no icon, leaving the label alone.
func iconLabelGeometry(r image.Rectangle, s image.Point, label string, f fontSet) iconLabelLayout {
	var g iconLabelLayout
	if s == (image.Point{}) {
		return g
	}
	if label == "" {
		g.icon = box(r.Min.X+(r.Dx()-s.X)/2, r.Min.Y+(r.Dy()-s.Y)/2, s.X, s.Y)
		return g
	}
	// A squarish button stacks its icon above the label when both fit; a wide one puts them
	// side by side.
	stack := r.Dx() < 2*r.Dy() && r.Dy() >= s.Y+iconGap+f.small.cap+2 && f.small.width(label) <= labelRoom(r)
	lw := f.title.width(label)
	// Side by side, a tight fit narrows the gap and the margins to keep the icon.
	gap, room := 2*iconGap, labelRoom(r)
	if s.X+gap+lw > room {
		gap, room = iconGap, r.Dx()-6
	}
	if w := s.X + gap + lw; !stack && w <= room && r.Dy() >= s.Y+4 {
		x := r.Min.X + (r.Dx()-w)/2
		g.icon = box(x, r.Min.Y+(r.Dy()-s.Y)/2, s.X, s.Y)
		g.label = box(x+s.X+gap, f.title.capTop(r), lw, f.title.line())
		return g
	}
	// Stacked, the label is in the small face, so the icon has room above it.
	m := f.small
	lw, h := m.width(label), s.Y+iconGap+m.cap
	if r.Dy() < h+2 || lw > labelRoom(r) {
		return g
	}
	top := r.Min.Y + (r.Dy()-h+1)/2
	g.icon = box(r.Min.X+(r.Dx()-s.X)/2, top, s.X, s.Y)
	g.label = box(r.Min.X+(r.Dx()-lw)/2, top+s.Y+iconGap-(m.ascent-m.cap), lw, m.line())
	g.small = true
	return g
}

// fontSet is the fonts that layout measures with.
type fontSet struct{ title, body, small *fontMetrics }

type itemListLayout struct {
	panel, back, cash, notice image.Rectangle
	rows                      [len(game.Items)]itemRow
}

// itemRow is one item's row. The shop sells it with buy; the overworld Bag has use for an
// item used on a Party monster, which opens the picker of the monsters it can help.
type itemRow struct {
	icon, name, owned, buy, use, desc image.Rectangle
	text                              string
}

func ownedItems(n int) string          { return fmt.Sprintf("×%d", n) }
func purchaseLabel(i game.Item) string { return fmt.Sprintf("Buy $%d", i.Price) }

// useLabel is the overworld Bag's button that opens an item's picker.
const useLabel = "Use"

// The wide layout fits the three columns to their content; portrait puts the
// description below the icon, quantity and purchase target.
func itemListGeometry(l layout, mode string, snares bool, f fontSet) itemListLayout {
	// Short menus space the rows closer so every item still fits.
	var g itemListLayout
	for _, gap := range []int{6, 2, 0} {
		if g = itemListRows(l, mode, snares, gap, f); g.panel.Max.Y <= l.menu.Max.Y {
			break
		}
	}
	return g
}

// itemListRows is itemListGeometry with rowGap pixels between rows.
func itemListRows(l layout, mode string, snares bool, rowGap int, f fontSet) itemListLayout {
	const inset, gap, rowHeight = 7, 6, 24
	const iconSize, iconGap, descWidth = 16, 5, 186
	var g itemListLayout
	shop, bag := mode == "shop", mode == "bag"
	cash := mode != "item-info"
	nameWidth, buyWidth := 0, 0
	for _, item := range game.Items {
		nameWidth = max(nameWidth, f.body.width(item.Name))
		buyWidth = max(buyWidth, f.title.width(purchaseLabel(item))+2*buttonPad+6)
	}
	ownedWidth := f.small.width(ownedItems(game.ItemStackMax))
	itemWidth := iconSize + iconGap + nameWidth + gap + ownedWidth
	useWidth := f.title.width(useLabel) + 2*buttonPad + 6
	columns := itemWidth
	if shop {
		columns += gap + buyWidth
	} else if bag {
		columns += gap + useWidth
	}
	width := l.menu.Dx()
	if l.wide {
		width = min(width, columns+gap+descWidth+2*inset)
	}
	x, y := l.menu.Min.X+(l.menu.Dx()-width)/2, l.menu.Min.Y
	area := box(x+inset, y+inset, width-2*inset, l.menu.Dy()-2*inset)
	g.back = backButton(area)
	top := area.Min.Y + 27
	if cash {
		g.cash = box(area.Min.X, top, area.Dx(), 16)
		top = g.cash.Max.Y + 2
	}
	for j, item := range game.Items {
		if !snares && item.Catch > 0 {
			continue
		}
		text := item.Description()
		dx, dy := area.Min.X, top+rowHeight+2
		if l.wide {
			dx, dy = area.Min.X+columns+gap, top
		}
		dw := area.Max.X - dx
		dh := len(f.small.wrap(text, dw)) * f.small.line()
		row := itemRow{
			icon:  box(area.Min.X, top+(rowHeight-iconSize)/2, iconSize, iconSize),
			name:  box(area.Min.X+iconSize+iconGap, top, nameWidth, rowHeight),
			owned: box(area.Min.X+itemWidth-ownedWidth, top, ownedWidth, rowHeight),
			desc:  box(dx, dy, dw, dh),
			text:  text,
		}
		if shop {
			row.buy = box(area.Min.X+itemWidth+gap, top, buyWidth, rowHeight)
		} else if bag && item.Usable() {
			row.use = box(area.Min.X+itemWidth+gap, top, useWidth, rowHeight)
		}
		g.rows[j] = row
		top = max(top+rowHeight, row.desc.Max.Y) + rowGap
	}
	if cash {
		lines := 2
		if l.wide {
			lines = 1
		}
		g.notice = box(area.Min.X, top, area.Dx(), lines*f.body.line())
		top = g.notice.Max.Y
	}
	g.panel = box(x, y, width, top+inset-y)
	return g
}

// uiSize is the UI's size in UI pixels for a canvas of w×h CSS pixels. It takes the
// canvas's aspect ratio, so the UI fills the canvas at any shape instead of leaving bars
// beside it: 240 pixels across the short side, or, on squarer canvases, uiMinLong along
// the long side and more than 240 across the short one, so the controls keep the room they
// need. Longer canvases give the extra length to the world view, which shows more of the
// map. Only whole-pixel rounding is left over, under a UI pixel, which Draw fills
// with the UI's background.
func uiSize(w, h int) (int, int) {
	w, h = max(1, w), max(1, h)
	if w > h {
		if w*240 < uiMinLong.X*h {
			return uiMinLong.X, uiMinLong.X * h / w
		}
		return w * 240 / h, 240
	}
	if h*240 < uiMinLong.Y*w {
		return uiMinLong.Y * w / h, uiMinLong.Y
	}
	return 240, h * 240 / w
}

// uiMinLong is the shortest long side of a landscape (X) or portrait (Y) UI.
// tools/browser_smoke.py's Game.layout mirrors uiSize.
var uiMinLong = image.Pt(425, 340)

// screenLayout places the scene, dialogue and controls. Portrait stacks them; landscape
// keeps the playfield at handheld size and puts the dialogue and controls in a column to
// its right, as wide as the controls' longest labels need. The overworld's view runs from
// the top bar to the controls, edge to edge, and the dialogue box covers its bottom only
// while it has something to say. A compact layout swaps the D-pad for a toolbar and
// shortens the dialogue (portrait) or narrows the column (landscape), and the scene and view
// take the room; the menu area is the same in both.
func screenLayout(w, h int, f fontSet, compact bool) layout {
	if w <= h {
		l := layout{bounds: box(0, 0, w, h), controls: box(2, h-2-padPanel, w-4, padPanel), menu: box(4, 26, w-8, h-30), compact: compact}
		dialogue := 70
		if compact {
			bar := compactBar
			if !compactOneRow(w, f) {
				bar = compactBars
			}
			l.controls = box(2, h-2-bar, w-4, bar)
			dialogue = compactDialogue
		}
		l.dialogue = box(4, l.controls.Min.Y-3-dialogue, w-8, dialogue)
		l.scene = image.Rect(4, 26, w-4, l.dialogue.Min.Y-4)
		l.view = image.Rect(0, headerHeight, w, l.controls.Min.Y)
		return l
	}
	column := controlWidth(f)
	if compact {
		column = compactWidth(f)
	}
	side := w - column - 4
	// The controls keep their size at the bottom on taller canvases (see uiSize); the
	// dialogue above them takes the extra height.
	l := layout{bounds: box(0, 0, w, h), scene: box(4, 26, side-8, h-30), dialogue: image.Rect(side, 26, side+column, h-wideControls-8),
		controls: box(side, h-4-wideControls, column, wideControls), menu: box(4, 26, w-8, h-30), wide: true, compact: compact}
	if compact {
		l.controls = box(side, h-4-compactToolbar, column, compactToolbar)
		l.dialogue.Max.Y = l.controls.Min.Y - 4
	}
	l.view = image.Rect(0, headerHeight, side-4, h)
	return l
}

// padPanel is the height of portrait's D-pad panel, and wideControls of landscape's
// control panel.
const padPanel, wideControls = 100, 132

// oldTile is the size in UI pixels the overworld's tiles had when the camera drew them at
// the interface's scale; worldScale picks a finer scale that shows more of the map.
const oldTile = 16

// worldGain is how many times as many tiles a side the overworld aims to show as it did at
// oldTile, and minGain the fewest it may show.
const worldGain, minGain = 1.4, 1.1

// camera is where a view of view artwork pixels starts on a map axis of size pixels to follow
// a rider at tile at. It centers the rider, stops at the map's edges and centers a map
// smaller than the view. inset pixels at the end of the view may be covered, so the camera
// can go that far past the map's end to keep the rider in sight.
func camera(size, view, inset int, at float64) int {
	const t = scenery.Tile
	lo := min(0, (size-view)/2)
	hi := max(lo, size-view+inset)
	return max(lo, min(hi, int(math.Round(at*t+t/2))-view/2))
}

// worldScale is the overworld's scale, in device pixels per artwork pixel, on a canvas of k
// device pixels per UI pixel. It is a whole number, or a half on small low density screens,
// so every artwork pixel covers the same device pixels and the art stays sharp. Whole scales
// are a factor apart, so some canvases land well off worldGain: of the scales showing at
// least minGain times the old camera's tiles a side, it picks the one nearest worldGain.
func worldScale(k float64) float64 {
	best, miss := .5, math.Inf(1)
	for s := .5; s <= max(1, math.Ceil(k)); s = math.Floor(s + 1) {
		gain := k * oldTile / scenery.Tile / s
		if d := math.Abs(math.Log(gain / worldGain)); gain >= minGain && d < miss {
			best, miss = s, d
		}
	}
	return best
}

// mapScale is the overworld's scale for a map of w×h artwork pixels shown in the UI rectangle
// view. A map that fits the view whole at a larger whole scale, such as a clinic, shop or gym,
// is drawn at the largest such scale, so a small room fills more of the view instead of
// floating in the middle of it. Every other map uses worldScale. Either way every artwork
// pixel covers the same whole number of device pixels, so the art stays sharp.
func (f canvasFit) mapScale(view image.Rectangle, w, h int) float64 {
	d, s := f.toDevice(view), f.world
	for next := math.Floor(s + 1); float64(w)*next <= float64(d.Dx()) && float64(h)*next <= float64(d.Dy()); next++ {
		s = next
	}
	return s
}

// visibleTiles is how many map tiles the UI rectangle view shows across and down.
func (f canvasFit) visibleTiles(view image.Rectangle) (float64, float64) {
	d := f.toDevice(view)
	return float64(d.Dx()) / f.world / scenery.Tile, float64(d.Dy()) / f.world / scenery.Tile
}

// artSize is the size in artwork pixels of the UI rectangle view, rounded up.
func (f canvasFit) artSize(view image.Rectangle) image.Point {
	d := f.toDevice(view)
	return image.Pt(int(math.Ceil(float64(d.Dx())/f.world)), int(math.Ceil(float64(d.Dy())/f.world)))
}

// nameScale is how many artwork pixels across each pixel of a nameplate's font covers.
// Nameplates are drawn in artwork pixels, finer than the interface's, so they stay compact,
// but each font pixel covers at least 0.6 interface pixels to stay legible.
func (f canvasFit) nameScale() int {
	return max(1, int(math.Ceil(.6*f.scale/f.world)))
}

// artToUI converts a length in artwork pixels to UI pixels, and uiToArt back.
func (f canvasFit) artToUI(v int) int { return int(math.Round(float64(v) * f.world / f.scale)) }
func (f canvasFit) uiToArt(v int) int { return int(math.Round(float64(v) * f.scale / f.world)) }

// canvasFit is how the UI fills a canvas: the canvas in device pixels, which is the size the
// game draws at so the browser never resamples it; the UI size; the scale and offset that
// center the UI in the canvas; and the overworld's scale in device pixels per artwork pixel.
type canvasFit struct {
	device, ui, offset image.Point
	scale, world       float64
}

// fitCanvas fits the UI to a canvas of cssW×cssH CSS pixels at dpr device pixels per CSS
// pixel, which is how big browsers make the canvas's drawing buffer.
func fitCanvas(cssW, cssH, dpr float64) canvasFit {
	device := image.Pt(max(1, int(cssW*dpr)), max(1, int(cssH*dpr)))
	w, h := uiSize(int(cssW), int(cssH))
	k := min(float64(device.X)/float64(w), float64(device.Y)/float64(h))
	offset := image.Pt(int((float64(device.X)-float64(w)*k)/2), int((float64(device.Y)-float64(h)*k)/2))
	return canvasFit{device, image.Pt(w, h), offset, k, worldScale(k)}
}

// toUI converts a point on the canvas, in device pixels, to the UI pixel drawn there.
func (f canvasFit) toUI(x, y int) (int, int) {
	return f.inverse(x, f.offset.X), f.inverse(y, f.offset.Y)
}

// toDevice converts a UI rectangle to device pixels.
func (f canvasFit) toDevice(r image.Rectangle) image.Rectangle {
	return image.Rect(f.device1(r.Min.X, f.offset.X), f.device1(r.Min.Y, f.offset.Y),
		f.device1(r.Max.X, f.offset.X), f.device1(r.Max.Y, f.offset.Y))
}

// device1 is where UI coordinate v starts on an axis of the canvas offset by offset.
func (f canvasFit) device1(v, offset int) int {
	return offset + int(math.Round(float64(v)*f.scale))
}

// inverse is the UI coordinate whose device pixels hold device coordinate d, which rounding
// may put a pixel either side of a plain division.
func (f canvasFit) inverse(d, offset int) int {
	v := int(math.Floor(float64(d-offset) / f.scale))
	if f.device1(v+1, offset) <= d {
		v++
	} else if f.device1(v, offset) > d {
		v--
	}
	return v
}

// placeCardShown and placeCardFade are how long the place card stays after entering a map
// and how long it then takes to fade out.
const placeCardShown, placeCardFade = 3 * time.Second, 600 * time.Millisecond

// placeCardAlpha is the place card's opacity a time after entering a map.
func placeCardAlpha(elapsed time.Duration) float64 {
	return min(1, max(0, float64(placeCardShown+placeCardFade-elapsed)/float64(placeCardFade)))
}

// placeCard is the card naming the place, centered at the top of the portrait viewport: the
// name above the subtitle, which wraps onto a second line rather than being cut short.
type placeCard struct {
	panel, name, subtitle image.Rectangle
	nameText              string
	subtitleLines         []string
}

// placeCardLines is how many lines the subtitle may take; the last is shortened to fit if
// need be.
const placeCardLines = 2

func placeCardGeometry(view image.Rectangle, name, subtitle string, f fontSet) placeCard {
	const pad, margin = 6, 5
	room := view.Dx() - 2*margin - 2*pad
	c := placeCard{nameText: f.title.fit(name, room), subtitleLines: f.small.wrap(subtitle, room)}
	if len(c.subtitleLines) > placeCardLines {
		rest := strings.Join(c.subtitleLines[placeCardLines-1:], " ")
		c.subtitleLines = append(c.subtitleLines[:placeCardLines-1], f.small.fit(rest, room))
	}
	w := f.title.width(c.nameText)
	for _, l := range c.subtitleLines {
		w = max(w, f.small.width(l))
	}
	w += 2 * pad
	lines := max(1, len(c.subtitleLines))
	h := pad/2 + f.title.line() + lines*f.small.line() + pad/2 + 1
	c.panel = box(view.Min.X+(view.Dx()-w)/2, view.Min.Y+margin, w, h)
	c.name = box(c.panel.Min.X+pad, c.panel.Min.Y+pad/2, w-2*pad, f.title.line())
	c.subtitle = box(c.name.Min.X, c.name.Max.Y, c.name.Dx(), lines*f.small.line())
	return c
}

const (
	// compactBar is the height of portrait's one-row toolbar, compactBars of its two-row
	// toolbar and compactDialogue that of its two-line dialogue box.
	compactBar, compactBars, compactDialogue = 34, 8 + 2*compactRow + compactBarGap, 56
	// compactRow is the height of a row of portrait's two-row toolbar.
	compactRow = 20
	// compactToolbar is the height of landscape's four-row toolbar, whose first row, Interact,
	// is compactLead pixels taller than the rest.
	compactToolbar = 8 + 4*toolbarRow + compactLead + 3*toolbarGap
	toolbarRow     = 22
	compactLead    = 6
	toolbarGap     = 3
)

// compactRows is how wide the buttons of the compact landscape toolbar's rows must be:
// Interact alone, Monsters and Bag, Menu and Emote, then D-pad alone, each with its icon
// beside its label except Monsters, whose label alone keeps the column, and so the map,
// about as wide as before.
func compactRows(f fontSet) [4][]int {
	return [4][]int{
		{iconLabelWidth("interact", interactLabel, f)},
		{f.title.width(monstersLabel) + 2*buttonPad, iconLabelWidth("bag", "Bag", f)},
		{iconLabelWidth("menu", menuLabel, f), iconLabelWidth("emote", emoteLabel, f)},
		{iconLabelWidth("up", showPadLabel, f)},
	}
}

// compactLabels are the compact portrait toolbar's buttons in its one row.
var compactLabels = []string{interactLabel, monstersLabel, "Bag", menuLabel, emoteLabel, showPadLabel}

// compactOneRow is whether a portrait UI w wide fits the compact toolbar's buttons in one
// row by their labels alone, with Interact the widest; otherwise the toolbar takes two rows.
func compactOneRow(w int, f fontSet) bool {
	return compactInteract(w, f) > f.title.width(monstersLabel)+2*buttonPad
}

// compactInteract is how wide Interact is in the compact portrait toolbar's one row, which
// gives it the room the other buttons' labels leave.
func compactInteract(w int, f fontSet) int {
	room := w - 4 - 8 - compactBarGap*(len(compactLabels)-1)
	for _, l := range compactLabels[1:] {
		room -= f.title.width(l) + 2*buttonPad
	}
	return room
}

// iconLabelWidth is the narrowest button that shows icon beside label (iconLabelGeometry's
// tight fit).
func iconLabelWidth(icon, label string, f fontSet) int {
	return iconSize(icon).X + iconGap + f.title.width(label) + 6
}

// compactWidth is the width of the compact landscape column: room for the toolbar's rows of
// buttons with their icons, and for every place and speaker name to wrap in the
// dialogue's title without breaking a word.
func compactWidth(f fontSet) int {
	label := 0
	for _, need := range compactRows(f) {
		w := toolbarGap*(len(need)-1) + 8
		for _, n := range need {
			w += n
		}
		label = max(label, w)
	}
	word := 0
	for _, m := range game.World {
		names := []string{m.Name}
		for _, npc := range m.NPCs {
			names = append(names, npc.Name)
		}
		for _, name := range names {
			for _, w := range strings.Fields(name) {
				word = max(word, f.title.width(w))
			}
		}
	}
	return max(label, word+30+12)
}

// Labels of the buttons that show and hide the D-pad.
const (
	showPadLabel = "D-pad"
	hidePadLabel = "Hide"
)

type customizationLayout struct {
	look, name, edit, reset, feedback image.Rectangle
}

func customizationGeometry(l layout) customizationLayout {
	r := l.menu.Inset(2)
	look, name := r, box(r.Min.X+6, r.Max.Y-72, r.Dx()-12, 72)
	if l.wide {
		split := (r.Min.X + r.Max.X) / 2
		look.Max.X = split
		name = box(split+2, r.Min.Y+64, r.Max.X-split-4, 72)
	}
	w := (name.Dx() - 4) / 2
	return customizationLayout{
		look: look, name: name,
		edit:     box(name.Min.X, name.Min.Y+21, w, 26),
		reset:    box(name.Min.X+w+4, name.Min.Y+21, name.Dx()-w-4, 26),
		feedback: box(name.Min.X, name.Min.Y+48, name.Dx(), 24),
	}
}

func streakGeometry(l layout) (details, close, notice image.Rectangle) {
	m := l.menu
	w, h := min(304, m.Dx()), 154
	details = box(m.Min.X+(m.Dx()-w)/2, m.Min.Y+(m.Dy()-h)/2, w, h)
	close = box(details.Min.X+10, details.Max.Y-34, w-20, 24)
	notice = box(l.scene.Min.X+4, l.scene.Min.Y+4, min(l.scene.Dx()-8, 173), 20)
	return
}

// The top bar is headerHeight pixels tall including its 1-pixel rim; everything in it is
// centered on the rows above the rim. Its sections are divided by thin separators and its
// buttons are borderless.
const (
	headerHeight   = 22
	headerControlY = 0
	headerControlH = headerHeight - 1 - 2*headerControlY
	headerIcon     = 20
	headerMargin   = 2
	headerGap      = 1
	// headerSection is the space either side of a separator.
	headerSection = 2
)

// onlineText is the top bar's count of riders online.
func onlineText(n int) string { return fmt.Sprintf("%d online", n) }

// streakCount is the top bar's streak count.
func streakCount(n int) string {
	if n > 999 {
		return "999+"
	}
	return fmt.Sprint(n)
}

type headerLayout struct {
	// bar is the top bar above its rim.
	bar, logo, streak, area, online, atlas, settings, sound image.Rectangle
	// dot is the connection light; label is where the connection text goes.
	dot, label image.Rectangle
	// separators are the x of the lines between sections.
	separators []int
}

// headerGeometry lays out the top bar for online riders, or a negative count while
// disconnected: the wordmark and streak on the left, the area or rider name (landscape
// only) in the middle, and the online count, map, settings and sound buttons on the right.
// Text is measured in the font text, drawn a pixel heavier. The count keeps the width of "99 online" up to 99
// riders so nothing shifts as riders come and go; only when a longer count leaves no room
// does the bar drop the wordmark.
func headerGeometry(l layout, text *fontMetrics, online int) headerLayout {
	w := l.bounds.Dx()
	g := headerLayout{bar: box(0, 0, w, headerHeight-1)}
	g.sound = box(w-headerMargin-headerIcon, headerControlY, headerIcon, headerControlH)
	g.settings = g.sound.Sub(image.Pt(headerIcon+headerGap, 0))
	g.atlas = g.settings.Sub(image.Pt(headerIcon+headerGap, 0))
	const pad, dot, gap = 2, 5, 3
	width := pad + dot + gap + text.width(onlineText(max(online, 99))) + 1 + pad
	g.online = box(g.atlas.Min.X-2*headerSection-1-width, headerControlY, width, headerControlH)
	g.dot = box(g.online.Min.X+pad, (g.bar.Dy()-dot)/2, dot, dot)
	g.label = image.Rect(g.dot.Max.X+gap, g.online.Min.Y, g.online.Max.X-pad, g.online.Max.Y)
	streak := streakWidth(text)
	x := headerMargin + 1
	wordmark := iconSize("wordmark").X + 1
	if x+wordmark+2*headerSection+1+streak+2*headerSection+1 <= g.online.Min.X {
		g.logo = box(x, 0, wordmark, g.bar.Dy())
		x = g.logo.Max.X + headerSection
		g.separators = append(g.separators, x)
		x += 1 + headerSection
	} else {
		x = headerMargin
	}
	g.streak = box(x, headerControlY, streak, headerControlH)
	g.separators = append(g.separators, g.streak.Max.X+headerSection, g.online.Max.X+headerSection)
	if l.wide {
		g.separators = append(g.separators, g.online.Min.X-headerSection-1)
		g.area = image.Rect(g.streak.Max.X+2*headerSection+1+4, 0, g.online.Min.X-2*headerSection-1-4, g.bar.Dy())
	}
	return g
}

// streakWidth is the width of the top bar's streak: its flame and room for "999+".
func streakWidth(text *fontMetrics) int {
	return 2 + iconSize("flame").X + 3 + text.width(streakCount(1000)) + 1 + 2
}

// headerNamePad is the room the top bar's name button leaves around the name.
const headerNamePad = 4

// headerName is the top bar's button for the rider's own trainer profile: the name in the
// area (landscape only) with a few pixels around it, at least as wide as two header icons
// and never past the area. Portrait has no room for the name, so it has no button; Settings'
// My profile opens the same profile there.
func headerName(g headerLayout, textW int) image.Rectangle {
	if g.area.Empty() {
		return image.Rectangle{}
	}
	w := min(max(textW, 2*headerIcon)+2*headerNamePad, g.area.Dx()+headerNamePad)
	return box(g.area.Min.X-headerNamePad, headerControlY, w, headerControlH)
}

// tooltipBox places a one-line tooltip of the given text size just below and right of
// the pointer at at, flipping above or left of it to stay inside bounds.
func tooltipBox(bounds image.Rectangle, at image.Point, textW, textH int) image.Rectangle {
	const pad, offset = 4, 12
	w, h := textW+2*pad, textH+2*pad-2
	x, y := at.X+4, at.Y+offset
	if x+w > bounds.Max.X {
		x = at.X - 4 - w
	}
	if y+h > bounds.Max.Y {
		y = at.Y - 4 - h
	}
	return box(min(max(bounds.Min.X, x), bounds.Max.X-w), max(bounds.Min.Y, y), w, h)
}

// controlWidth is the narrowest landscape control column whose battle moves, party
// monsters and tabs fit their labels. It is at least 156 pixels, its width before it was
// measured. The panel's 5-pixel inset surrounds the cells.
func controlWidth(f fontSet) int {
	move := 0
	for _, mv := range game.Moves {
		move = max(move, f.small.width(mv.Name), f.small.width(moveDetail(mv, mv.PP)))
	}
	// The party once sat here three to a row, each name above its HP. The column keeps that
	// width, so the landscape layout is unchanged, and switchGeometry's two columns of cards
	// have room for a name beside its emblem.
	monster := f.small.width(fmt.Sprintf("%d HP", maxHP()))
	for _, d := range game.Dex {
		monster = max(monster, f.body.width(d.Name))
	}
	inner := max(gridWidth(2, move+2*buttonPad), gridWidth(3, monster+2*buttonPad),
		tabsWidth(battleTabLabels(true, false), f), tabsWidth(battleTabLabels(false, true), f))
	return max(156, inner+10)
}

const cellGap = 3

func gridWidth(columns, cell int) int { return columns*cell + (columns-1)*cellGap }

// switchLayout is the battle's monster selection: a panel over the dialogue and controls
// with a heading, the party's cards two to a row in party order, and the battle tabs where
// they always are.
type switchLayout struct {
	panel, heading image.Rectangle
	cards          [game.PartyMax]switchCard
	tabs           []image.Rectangle
}

// switchCard is a selection card: the type emblem and name on its first line, the HUD's HP
// bar below them and, at the bottom, the level on the left and the HP on the right. name and
// detail are line boxes; the bar includes its HP label, as hpBar draws it.
type switchCard struct {
	card, emblem, name, bar, detail image.Rectangle
}

// switchGeometry lays out the monster selection. Cards are as tall as the panel allows,
// which keeps them comfortably above touch size on phones.
func switchGeometry(l layout, labels []string, f fontSet) switchLayout {
	g := switchLayout{panel: image.Rect(l.controls.Min.X, l.dialogue.Min.Y, l.controls.Max.X, l.controls.Max.Y)}
	r := g.panel.Inset(5)
	g.heading = box(r.Min.X, r.Min.Y, r.Dx(), f.title.line())
	g.tabs = battleControls(l.controls, 2, 2, labels, f).tabs
	const columns, rows = 2, game.PartyMax / 2
	// The cards start below Continue, which may have just shown over the heading.
	top := max(g.heading.Max.Y, continueButton(l, f).Max.Y) + cellGap
	w := (r.Dx() - cellGap*(columns-1)) / columns
	h := (r.Max.Y - tabHeight - cellGap - top - cellGap*(rows-1)) / rows
	for i := range g.cards {
		g.cards[i] = cardLines(box(r.Min.X+(w+cellGap)*(i%columns), top+(h+cellGap)*(i/columns), w, h), f)
	}
	return g
}

// cardLines centers a selection card's lines in card, spaced as on the battle HUD's status
// cards: the HP bar 4 pixels below the name's baseline and the numbers' capitals a pixel
// below the bar.
func cardLines(card image.Rectangle, f fontSet) switchCard {
	const barGap = 4
	content := f.title.cap + barGap + hpBarHeight + 1 + f.small.cap + f.small.descent
	baseline := card.Min.Y + (card.Dy()-content)/2 + f.title.cap
	// Shrunken cards lift their lines so the HP numbers stay inside.
	numbersBottom := barGap + (hpBarHeight-f.small.cap)/2 - (f.small.ascent - f.small.cap) + f.small.line()
	baseline -= max(0, baseline+numbersBottom-card.Max.Y)
	left, right := card.Min.X+buttonPad+1, card.Max.X-buttonPad-1
	c := switchCard{card: card, emblem: box(left, baseline+1-emblemBox, emblemBox, emblemBox)}
	c.name = image.Rect(c.emblem.Max.X+2, baseline-f.title.ascent, right, baseline-f.title.ascent+f.title.line())
	c.bar = image.Rect(left, baseline+barGap, right, baseline+barGap+hpBarHeight)
	detail := c.bar.Max.Y + 1 + f.small.cap - f.small.ascent
	c.detail = image.Rect(left, detail, right, detail+f.small.line())
	return c
}

// hpBarHeight is the height of the battle HUD's HP bar; hpLabelWidth is the room its gold
// HP label takes on the left.
const hpBarHeight, hpLabelWidth = 6, 15

func levelText(level int) string     { return fmt.Sprintf("Lv%d", level) }
func hpNumbers(hp, total int) string { return fmt.Sprintf("%d/%d", hp, total) }

// barBeside shortens a card's HP bar so it ends before numbers drawn right-aligned at
// right, which at high levels may be wider than the card left room for.
func barBeside(bar image.Rectangle, right int, numbers string, f *fontMetrics) image.Rectangle {
	bar.Max.X = max(bar.Min.X+hpLabelWidth, min(bar.Max.X, right-f.width(numbers)-4))
	return bar
}

// switchHP is a selection card's HP text: current/max, or only the current HP when that
// and the level don't both fit the room, as can happen at very high levels.
func switchHP(hp, total int, level string, room int, f *fontMetrics) string {
	if text := hpNumbers(hp, total); f.width(level)+6+f.width(text) <= room {
		return text
	}
	return fmt.Sprint(hp)
}

const faintedLabel = "Fainted"

// switchable is whether party slot i can be sent in: it is conscious and not already out.
func switchable(p *game.Player, i int) bool {
	return i != p.Battle.Active && p.Party[i].HP > 0
}

// maxHP is the most HP any monster can have.
// widestLevel is the level that level, HP and XP text is sized for. Riders' monsters and
// gym rematch foes level without a cap; three digits leave room for a long climb.
const widestLevel = 999

func maxHP() int {
	hp := 0
	for _, d := range game.Dex {
		hp = max(hp, d.HP+4*game.MaxLevel)
	}
	return hp
}

func moveDetail(mv game.Move, pp int) string {
	return fmt.Sprintf("%s · %d PP", game.Elements[mv.Type], pp)
}

// battleTabLabels names the tabs under the battle controls: Bag is only for wild and
// trainer battles; duels can be forfeited and wild battles run from.
func battleTabLabels(duel, wild bool) []string {
	tabs := []string{"Move"}
	if !duel {
		tabs = append(tabs, "Bag")
	}
	tabs = append(tabs, "Swap")
	if duel {
		tabs = append(tabs, "Forfeit")
	} else if wild {
		tabs = append(tabs, "Run")
	}
	return tabs
}

const tabGap = 2

func tabsWidth(labels []string, f fontSet) int { return rowWidth(labels, tabGap, f) }

// battleLayout is the battle controls inside the controls panel.
type battleLayout struct {
	inner image.Rectangle
	cells []image.Rectangle
	tabs  []image.Rectangle
}

const tabHeight = 21

// battleControls lays out a grid of cells above a row of tabs. Tabs share the width in
// proportion to their labels, so short labels such as Move and Swap are never cut.
func battleControls(controls image.Rectangle, columns, rows int, labels []string, f fontSet) battleLayout {
	r := controls.Inset(5)
	l := battleLayout{inner: r}
	w := (r.Dx() - cellGap*(columns-1)) / columns
	h := (r.Dy() - tabHeight - cellGap - cellGap*rows) / rows
	for i := range columns * rows {
		l.cells = append(l.cells, box(r.Min.X+(w+cellGap)*(i%columns), r.Min.Y+(h+cellGap)*(i/columns), w, h))
	}
	// Tabs are quarter-width slots from the left, as long as their labels fit.
	row := r.Dx()
	slot := (r.Dx() - 3*tabGap) / 4
	if equalFits(labels, slot, f) {
		row = len(labels)*slot + (len(labels)-1)*tabGap
	}
	l.tabs = labelRow(box(r.Min.X, r.Max.Y-tabHeight, row, tabHeight), labels, tabGap, f)
	return l
}

func equalFits(labels []string, w int, f fontSet) bool {
	for _, label := range labels {
		if f.title.width(label)+2*buttonPad > w {
			return false
		}
	}
	return true
}

// The Party and Storage actions say where a monster goes, so Storage never reads as a shop.
const (
	moveLabel = "Move to Storage"
	addLabel  = "Add to Party"
)

// partyActions are a Party monster's buttons: Lead, Move to Storage, then one for each
// item used on a monster, in item order.
var partyActions = append([]string{"Lead", moveLabel}, usableItemNames()...)

func usableItemNames() []string {
	var names []string
	for _, item := range game.Items {
		if item.Usable() {
			names = append(names, item.Name)
		}
	}
	return names
}

// partyActionsHeight is the height of Party's actions in width: one row of buttons when
// every label fits, otherwise two rows as tall as tabs, so a whole party still fits one
// page on short portrait screens.
func partyActionsHeight(width int, f fontSet) int {
	if rowWidth(partyActions, 2, f) <= width {
		return 24
	}
	return 2*tabHeight + 2
}

// partyActionButtons divides r, partyActionsHeight tall, among partyActions: in one row,
// or two rows, Lead and Move to Storage above the items.
func partyActionButtons(r image.Rectangle, f fontSet) []image.Rectangle {
	if r.Dy() < 2*tabHeight+2 {
		return labelRow(r, partyActions, 2, f)
	}
	half := len(partyActions) / 2
	top := labelRow(box(r.Min.X, r.Min.Y, r.Dx(), tabHeight), partyActions[:half], 2, f)
	return append(top, labelRow(box(r.Min.X, r.Max.Y-tabHeight, r.Dx(), tabHeight), partyActions[half:], 2, f)...)
}

// labelRow divides row into buttons that fit their labels: equal widths when every label
// fits one, otherwise each label's width plus an even share of what's left, so short
// labels such as Move and Swap are never cut.
func labelRow(row image.Rectangle, labels []string, gap int, f fontSet) []image.Rectangle {
	n := len(labels)
	need := make([]int, n)
	spare := row.Dx() - gap*(n-1)
	equal := equalFits(labels, spare/n, f)
	for i, label := range labels {
		need[i] = f.title.width(label) + 2*buttonPad + 2
		if equal {
			need[i] = spare / n
		}
	}
	for _, w := range need {
		spare -= w
	}
	spare = max(0, spare)
	var out []image.Rectangle
	x := row.Min.X
	for i := range labels {
		w := need[i] + spare/n
		if i < spare%n && !equal {
			w++
		}
		out = append(out, box(x, row.Min.Y, w, row.Dy()))
		x += w + gap
	}
	return out
}

// fitRow divides row into buttons gap pixels apart, each at least as wide as its need, and
// gives what's left a pixel at a time to the narrowest, so the row is as even as it can be.
func fitRow(row image.Rectangle, need []int, gap int) []image.Rectangle {
	w := slices.Clone(need)
	spare := row.Dx() - gap*(len(w)-1)
	for _, n := range w {
		spare -= n
	}
	for ; spare > 0; spare-- {
		w[slices.Index(w, slices.Min(w))]++
	}
	out := make([]image.Rectangle, len(w))
	x := row.Min.X
	for i, n := range w {
		out[i] = box(x, row.Min.Y, n, row.Dy())
		x += n + gap
	}
	return out
}

// stackedNeeds is how wide buttons must be to show labels in the small face below an icon.
func stackedNeeds(labels []string, f fontSet) []int {
	need := make([]int, len(labels))
	for i, l := range labels {
		need[i] = f.small.width(l) + 2*buttonPad + 2
	}
	return need
}

// rowWidth is the narrowest row that fits labels as buttons gap pixels apart.
func rowWidth(labels []string, gap int, f fontSet) int {
	w := gap * (len(labels) - 1)
	for _, l := range labels {
		w += f.title.width(l) + 2*buttonPad + 2
	}
	return w
}

// moveText is where a move button shows its name and, below it, its type and PP: centered
// in the space above the PP bar, but never closer than a pixel to the top.
func moveText(r image.Rectangle) (name, detail image.Rectangle) {
	top := r.Min.Y + max(1, (r.Dy()-6-24)/2)
	return box(r.Min.X, top, r.Dx(), 12), box(r.Min.X, top+12, r.Dx(), 12)
}

const skipHint = "Tap Continue or press Enter"

// cellText places a name and a detail inside a button: side by side when both fit on one
// line, otherwise stacked and centered. ok is false when neither arrangement fits.
func cellText(r image.Rectangle, name, detail string, f fontSet) (nameAt, detailAt image.Rectangle, ok bool) {
	nw, dw := f.title.width(name), f.small.width(detail)
	room := r.Inset(buttonPad + 3)
	if nw+6+dw <= room.Dx() {
		y := r.Min.Y + (r.Dy()-f.body.cap+1)/2 - (f.body.ascent - f.body.cap)
		baseline := y + f.body.ascent
		return box(room.Min.X, y, nw, f.body.line()), box(room.Max.X-dw, baseline-f.small.ascent, dw, f.small.line()), true
	}
	h := f.body.line() + f.small.line()
	y := r.Min.Y + (r.Dy()-h)/2
	nameAt = box(r.Min.X+(r.Dx()-nw)/2, y, nw, f.body.line())
	detailAt = box(r.Min.X+(r.Dx()-dw)/2, y+f.body.line(), dw, f.small.line())
	inside := r.Inset(2)
	return nameAt, detailAt, nw <= labelRoom(r) && dw <= labelRoom(r) && detailAt.Max.Y <= inside.Max.Y+f.small.descent && y >= inside.Min.Y
}

// padLayout is the overworld controls: arrows by direction (down, left, right, up), the
// pad's center, the action buttons and the button that shows or hides the D-pad. A compact
// layout has no arrows or center. targets are where each arrow takes a touch: the arm
// itself and, in portrait, the free space beyond it, so a thumb that drifts off the pad
// still steers. plain is whether the buttons show their labels without icons.
type padLayout struct {
	arrows, targets                           [4]image.Rectangle
	hub                                       image.Rectangle
	interact, emote, party, bag, menu, toggle image.Rectangle
	plain                                     bool
}

// Labels of the overworld's action buttons.
const (
	interactLabel = "Interact"
	emoteLabel    = "Emote"
)

func overworldControls(l layout, f fontSet) padLayout {
	var p padLayout
	r := l.controls
	if l.compact {
		inside := r.Inset(4)
		if !l.wide {
			if compactOneRow(l.bounds.Dx(), f) {
				// Labels alone, as narrow as they fit, and Interact the rest.
				need := []int{compactInteract(l.bounds.Dx(), f)}
				for _, label := range compactLabels[1:] {
					need = append(need, f.title.width(label)+2*buttonPad)
				}
				row := fitRow(inside, need, compactBarGap)
				p.interact, p.party, p.bag, p.menu, p.emote, p.toggle = row[0], row[1], row[2], row[3], row[4], row[5]
				p.plain = true
				return p
			}
			// Two rows of icons beside labels: Interact, taking the room Emote and D-pad
			// leave, above Monsters, Bag and Menu.
			d, e := iconLabelWidth("up", showPadLabel, f), iconLabelWidth("emote", emoteLabel, f)
			p.toggle = box(inside.Max.X-d, inside.Min.Y, d, compactRow)
			p.emote = box(p.toggle.Min.X-compactBarGap-e, inside.Min.Y, e, compactRow)
			p.interact = image.Rect(inside.Min.X, inside.Min.Y, p.emote.Min.X-compactBarGap, p.toggle.Max.Y)
			row := fitRow(image.Rect(inside.Min.X, p.toggle.Max.Y+compactBarGap, inside.Max.X, inside.Max.Y),
				[]int{iconLabelWidth("party", monstersLabel, f), iconLabelWidth("bag", "Bag", f), iconLabelWidth("menu", menuLabel, f)}, compactBarGap)
			p.party, p.bag, p.menu = row[0], row[1], row[2]
			return p
		}
		needs := compactRows(f)
		y := inside.Min.Y
		for i, b := range [][]*image.Rectangle{{&p.interact}, {&p.party, &p.bag}, {&p.menu, &p.emote}, {&p.toggle}} {
			h := toolbarRow
			if i == 0 {
				h += compactLead
			}
			row := fitRow(box(inside.Min.X, y, inside.Dx(), h), needs[i], toolbarGap)
			for j := range b {
				*b[j] = row[j]
			}
			y += h + toolbarGap
		}
		return p
	}
	// One connected cross: four arms around a recessed center, each arm a direction's target.
	size, x, y, gap := padArm, r.Min.X+5, r.Min.Y+5, 5
	if l.wide {
		size, gap = padArmWide, 4
	}
	for _, d := range []struct{ x, y, dir int }{{1, 0, 3}, {0, 1, 1}, {2, 1, 2}, {1, 2, 0}} {
		p.arrows[d.dir] = box(x+d.x*size, y+d.y*size, size, size)
	}
	p.targets = p.arrows
	p.hub = box(x+size, y+size, size, size)
	right := x + 3*size + gap
	labels := []string{monstersLabel, "Bag", menuLabel}
	if l.wide {
		// Interact and Hide beside the pad, and Monsters, Bag, Menu and Emote in a row below it.
		w := r.Max.X - 5 - right
		p.interact = box(right, y, w, 2*size-8)
		p.toggle = box(right, p.interact.Max.Y+2, w, y+3*size-p.interact.Max.Y-2)
		row := fitRow(image.Rect(r.Min.X+5, y+3*size+5, r.Max.X-5, r.Max.Y-5), stackedNeeds(append(labels, emoteLabel), f), 4)
		p.party, p.bag, p.menu, p.emote = row[0], row[1], row[2], row[3]
		return p
	}
	// In portrait the arms' targets reach past the cross: up to the panel's top, left and
	// down to the screen's edges, and right halfway to the buttons.
	p.targets[3].Min.Y = r.Min.Y
	p.targets[1].Min.X = l.bounds.Min.X
	p.targets[0].Max.Y = l.bounds.Max.Y
	p.targets[2].Max.X += gap / 2
	w := r.Max.X - 5 - right
	p.interact = box(right, y, w, 30)
	row := fitRow(box(right, y+33, w, 31), stackedNeeds(labels, f), 4)
	p.party, p.bag, p.menu = row[0], row[1], row[2]
	// Hide is small text on the panel's lower edge whose target reaches the screen's, and
	// Emote fills the rest of that edge.
	hide := f.small.width(hidePadLabel) + 1 + iconGap + iconSize("down").X + 12
	p.toggle = image.Rect(r.Max.X-4-hide, p.party.Max.Y+1, r.Max.X-4, l.bounds.Max.Y)
	p.emote = image.Rect(right, p.party.Max.Y+2, p.toggle.Min.X-3, r.Max.Y-2)
	return p
}

// padArm is the size of the D-pad's arms in portrait, and padArmWide in landscape.
const padArm, padArmWide = 30, 26

// compactBarGap is the gap between the compact portrait toolbar's six buttons.
const compactBarGap = 2

// transitionLayout is a scene transition's message box: one panel over the dialogue box and
// the controls, with the title, Continue in the top right, the message, the » that shows it
// waits and, where there is room, the skip hint along the bottom.
type transitionLayout struct {
	panel, cont, text, hint image.Rectangle
	title                   []string
	// titleY is the top of the title's first line.
	titleY  int
	chevron image.Point
}

// continueButton is the Continue button of a scene transition, in the dialogue box's top
// right beside the title. The battle menu and the monster selection that replace the
// message have no button there, so a tap meant for Continue as a message reads on by itself
// lands on nothing.
func continueButton(l layout, f fontSet) image.Rectangle {
	w := f.title.width(continueLabel) + 2*buttonPad + 2
	return box(l.dialogue.Max.X-4-w, l.dialogue.Min.Y+3, w, 20)
}

// inviteButtons are a duel or trade invite's buttons in the control panel: Accept (or
// Cancel, for the rider who sent it) above Decline.
func inviteButtons(l layout) (first, second image.Rectangle) {
	r := l.controls.Inset(6)
	return box(r.Min.X, r.Min.Y+12, r.Dx(), 30), box(r.Min.X, r.Min.Y+48, r.Dx(), 30)
}

// transitionGeometry lays out a transition titled title. The title wraps beside Continue,
// or below it in a narrow column, rather than being shortened, and the message starts below both.
func transitionGeometry(l layout, title string, f fontSet) transitionLayout {
	g := transitionLayout{panel: l.dialogue.Union(l.controls)}
	g.cont = continueButton(l, f)
	inside := g.panel.Inset(6)
	room := g.cont.Min.X - 4 - inside.Min.X
	g.titleY = inside.Min.Y
	if room < inside.Dx()/2 {
		// A narrow column has the title below Continue rather than squeezed beside it.
		g.titleY, room = g.cont.Max.Y+1, inside.Dx()
	}
	g.title = f.title.wrap(title, room)
	g.text = inside
	g.text.Min.Y = max(g.titleY+len(g.title)*f.title.line(), g.cont.Max.Y) + 1
	g.chevron = image.Pt(inside.Max.X-f.body.width("»"), inside.Max.Y-f.body.line())
	g.text.Max.Y += 2 // The last line's descenders may overlap the inner padding.
	if !l.compact {
		w := g.chevron.X - 6 - inside.Min.X
		h := len(f.small.wrap(skipHint, w)) * f.small.line()
		g.hint = box(inside.Min.X, inside.Max.Y-h, w, h)
		g.text.Max.Y = g.hint.Min.Y - 2
	}
	return g
}

const continueLabel = "Continue  »"

// dialogueTitle is the dialogue box's title as drawn, leaving room for the page button:
// shortened to one line, or in the narrow compact column wrapped onto as many as it needs.
func dialogueTitle(l layout, title string, f fontSet) []string {
	room := l.dialogue.Inset(6).Dx() - 30
	if l.compact {
		return f.title.wrap(title, room)
	}
	return []string{f.title.fit(title, room)}
}

// dialogueText is the area below a dialogue title of titleLines lines.
func dialogueText(l layout, titleLines int, f fontSet) image.Rectangle {
	r := l.dialogue.Inset(6)
	r.Min.Y += titleLines*f.title.line() + 1
	r.Max.Y += 2 // The last line's descenders may overlap the inner padding.
	return r
}

// promptLayout places a prompt: who speaks and their role, what they say, any facts, and
// the answers along the bottom. Line positions are line-box tops.
type promptLayout struct {
	panel                     image.Rectangle
	name                      string
	nameY, roleY, textY, facY int
	text, facts               []string
	buttons                   []image.Rectangle
}

// promptButton is a prompt answer's height: about 44 CSS pixels on a phone.
const promptButton = 30

// promptGeometry covers the dialogue box and controls with prompt p, growing up over the
// scene when its text needs more room. Landscape's compact column is too narrow for it, so
// there it is as wide as the column beside the D-pad.
func promptGeometry(l layout, p line, f fontSet) promptLayout {
	const pad, gap = 8, 4
	left := l.dialogue.Min.X
	if l.wide {
		left = max(l.scene.Min.X, min(left, l.dialogue.Max.X-controlWidth(f)))
	}
	w := l.dialogue.Max.X - left - 2*pad
	g := promptLayout{name: f.title.fit(p.speaker, w)}
	text := p.text
	if p.facts != "" {
		text = `"` + text + `"`
		g.facts = []string{p.facts}
		if before, after, ok := strings.Cut(p.facts, ", "); ok && f.body.width(p.facts) > w {
			g.facts = []string{before + ",", after}
		}
	}
	g.text = f.body.wrap(text, w)
	labels := p.labels()
	n := len(labels)
	rows := 1
	if rowWidth(labels, cellGap, f) > w {
		rows = n
	}
	buttons := rows*promptButton + (rows-1)*cellGap
	h := pad + f.title.line() + gap + len(g.text)*f.body.line() + gap + buttons + pad
	if p.role != "" {
		h += f.small.line()
	}
	if len(g.facts) > 0 {
		h += len(g.facts)*f.body.line() + gap
	}
	bottom := l.controls.Max.Y
	top := max(l.scene.Min.Y, min(l.dialogue.Min.Y, bottom-h))
	g.panel = image.Rect(left, top, l.dialogue.Max.X, bottom)
	y := top + pad
	g.nameY, y = y, y+f.title.line()
	if p.role != "" {
		g.roleY, y = y, y+f.small.line()
	}
	g.textY = y + gap
	g.facY = g.textY + len(g.text)*f.body.line() + gap
	row := box(g.panel.Min.X+pad, bottom-pad-buttons, w, promptButton)
	if rows == 1 {
		g.buttons = labelRow(row, labels, cellGap, f)
	} else {
		for i := range n {
			g.buttons = append(g.buttons, row.Add(image.Pt(0, i*(promptButton+cellGap))))
		}
	}
	return g
}

// rosterLayout is the Party and Storage panel: tabs for the two lists beside Back, a grid of
// monster cards sized to the screen, the page controls when one page can't hold the list,
// and, at the bottom, the selected monster's summary, its actions and the menu notice.
type rosterLayout struct {
	tabs                 [2]image.Rectangle
	back                 image.Rectangle
	cards                []rosterCard
	columns, rows        int
	cardHeight           int
	prev, next, position image.Rectangle
	summary, actions     image.Rectangle
	notice               image.Rectangle
}

// rosterCard is one monster's card: a small sprite on the left, then the type emblem, name
// and level on the first line, and the battle HUD's HP bar with the HP numbers below them.
type rosterCard struct {
	card, sprite, emblem, name, level, bar, hp image.Rectangle
}

const (
	rosterCardHeight = 28
	// Cards shrink, down to rosterCardMin, where that fits the whole party on one page.
	rosterCardMin = 24
	// Monster sprites are 64×56; cards show them at 3/8 scale.
	rosterSpriteScale            = .375
	rosterSpriteW, rosterSpriteH = 24, 21
	rosterGap                    = cellGap
	rosterBarMin                 = 20
)

// The tabs keep the width of their longest count, so they don't shift as monsters move.
func rosterTabLabels(party, storage int) [2]string {
	return [2]string{fmt.Sprintf("Party %d", party), fmt.Sprintf("Storage %d", storage)}
}

func rosterPosition(first, last, n int) string { return fmt.Sprintf("%d–%d of %d", first, last, n) }

const prevLabel, nextLabel = "« Prev", "Next »"

// rosterNameWidth is the widest species name in the title font.
func rosterNameWidth(f fontSet) int {
	w := 0
	for _, d := range game.Dex {
		w = max(w, f.title.width(d.Name))
	}
	return w
}

// rosterCardLevel is the level roster cards leave room for beside every species name, so
// desktops keep three columns. A longer level shortens a long name as it is drawn.
const rosterCardLevel = 99

// rosterCardWidth is the narrowest card that shows every species name with a two-digit
// level beside it, and a usable HP bar beside the most HP.
func rosterCardWidth(f fontSet) int {
	line := max(emblemBox+2+rosterNameWidth(f)+4+f.small.width(levelText(rosterCardLevel)),
		hpLabelWidth+rosterBarMin+4+f.small.width(hpNumbers(maxHP(), maxHP())))
	return 3 + rosterSpriteW + 3 + line + buttonPad + 1
}

// rosterXP is the summary's experience text.
func rosterXP(m game.Monster) string { return fmt.Sprintf("XP %d/%d", m.XP, m.NextXP()) }

// rosterSummaryWidth is the narrowest summary that shows any name with a large XP count.
func rosterSummaryWidth(f fontSet) int {
	return rosterSpriteW + 3 + rosterNameWidth(f) + 6 + f.small.width("XP 99999/99999")
}

// rosterGeometry lays out the Party (party) or Storage panel for a list of n monsters. Cards are a
// fixed, touch-friendly height in as many columns and rows as the menu holds, so a larger
// screen shows more at once; page controls appear only when the list needs them, beside the
// tabs if the top row has room and otherwise in a row of their own under the cards. On the
// shortest screens cards get a little shorter so the whole party still fits one page.
func rosterGeometry(l layout, n int, party bool, f fontSet) rosterLayout {
	r := l.menu.Inset(7)
	var g rosterLayout
	g.back = backButton(r)
	longest := rosterTabLabels(game.PartyMax, game.StorageMax)
	for i := range g.tabs {
		w := f.title.width(longest[i]) + 2*buttonPad + 2
		x := r.Min.X
		if i > 0 {
			x = g.tabs[i-1].Max.X + 2
		}
		g.tabs[i] = box(x, r.Min.Y, w, 23)
	}
	lines := 2
	if l.wide {
		lines = 1
	}
	g.notice = box(r.Min.X, r.Max.Y-lines*f.body.line(), r.Dx(), lines*f.body.line())
	// Storage's only action is Add to Party, and a trade's pick only offers the monster.
	actions, h := max(f.title.width(addLabel), f.title.width(tradeOfferLabel))+2*buttonPad+2, 24
	if party {
		actions, h = rowWidth(partyActions, 2, f), partyActionsHeight(r.Dx(), f)
	}
	if r.Dx() >= rosterSummaryWidth(f)+6+actions {
		// Wide menus put the summary and the actions on one row.
		g.actions = box(r.Max.X-actions, g.notice.Min.Y-2-24, actions, 24)
		g.summary = image.Rect(r.Min.X, g.actions.Min.Y, g.actions.Min.X-6, g.actions.Max.Y)
	} else {
		g.actions = box(r.Min.X, g.notice.Min.Y-2-h, r.Dx(), h)
		g.summary = box(r.Min.X, g.actions.Min.Y-2-22, r.Dx(), 22)
	}
	top, bottom := g.tabs[0].Max.Y+4, g.summary.Min.Y-4
	cw := rosterCardWidth(f)
	g.columns = max(1, (r.Dx()+rosterGap)/(cw+rosterGap))
	g.cardHeight = rosterCardHeight
	fit := func() int { return max(1, (bottom-top+rosterGap)/(g.cardHeight+rosterGap)) }
	if party := (game.PartyMax + g.columns - 1) / g.columns; fit() < party {
		g.cardHeight = max(rosterCardMin, (bottom-top+rosterGap)/party-rosterGap)
	}
	g.rows = fit()
	if n > g.columns*g.rows {
		prev := f.title.width(prevLabel) + 2*buttonPad + 2
		next := f.title.width(nextLabel) + 2*buttonPad + 2
		position := f.small.width(rosterPosition(game.StorageMax, game.StorageMax, game.StorageMax))
		if free := g.back.Min.X - 4 - (g.tabs[1].Max.X + 4); free >= prev+next+position+8 {
			g.next = box(g.back.Min.X-4-next, r.Min.Y, next, 23)
			g.position = box(g.next.Min.X-4-position, r.Min.Y, position, 23)
			g.prev = box(g.position.Min.X-4-prev, r.Min.Y, prev, 23)
		} else {
			y := bottom - 23
			bottom = y - 4
			g.prev = box(r.Min.X, y, prev, 23)
			g.next = box(r.Max.X-next, y, next, 23)
			g.position = image.Rect(g.prev.Max.X+4, y, g.next.Min.X-4, y+23)
			g.rows = fit()
		}
	}
	w := (r.Dx() - rosterGap*(g.columns-1)) / g.columns
	for i := range g.columns * g.rows {
		x, y := r.Min.X+(w+rosterGap)*(i%g.columns), top+(g.cardHeight+rosterGap)*(i/g.columns)
		g.cards = append(g.cards, rosterCardLines(box(x, y, w, g.cardHeight), f))
	}
	return g
}

// perPage is how many cards one page shows.
func (g rosterLayout) perPage() int { return len(g.cards) }

// pages is how many pages a list of n monsters takes.
func (g rosterLayout) pages(n int) int { return max(1, (n+g.perPage()-1)/g.perPage()) }

// rosterCardLines centers a card's sprite and its two lines, spaced like the battle HUD's
// status cards: the HP bar 4 pixels below the name's baseline, its numbers beside it.
func rosterCardLines(card image.Rectangle, f fontSet) rosterCard {
	const barGap = 4
	k := rosterCard{card: card}
	k.sprite = box(card.Min.X+3, card.Min.Y+(card.Dy()-rosterSpriteH+1)/2, rosterSpriteW, rosterSpriteH)
	content := f.title.cap + barGap + hpBarHeight
	baseline := card.Min.Y + (card.Dy()-content)/2 + f.title.cap
	// Shrunken cards lift their lines so the HP numbers stay inside.
	numbersBottom := barGap + (hpBarHeight-f.small.cap)/2 - (f.small.ascent - f.small.cap) + f.small.line()
	baseline -= max(0, baseline+numbersBottom-card.Max.Y)
	left, right := k.sprite.Max.X+3, card.Max.X-buttonPad-1
	k.emblem = box(left, baseline+1-emblemBox, emblemBox, emblemBox)
	level := f.small.width(levelText(rosterCardLevel))
	k.level = image.Rect(right-level, baseline-f.small.ascent, right, baseline-f.small.ascent+f.small.line())
	k.name = image.Rect(k.emblem.Max.X+2, baseline-f.title.ascent, k.level.Min.X-4, baseline-f.title.ascent+f.title.line())
	hp := f.small.width(hpNumbers(maxHP(), maxHP()))
	k.bar = image.Rect(left, baseline+barGap, right-hp-4, baseline+barGap+hpBarHeight)
	// The numbers' capitals sit centered on the bar.
	numbers := k.bar.Min.Y + (hpBarHeight-f.small.cap)/2 - (f.small.ascent - f.small.cap)
	k.hp = image.Rect(right-hp, numbers, right, numbers+f.small.line())
	return k
}

// nameRoom is how wide a roster card's name may be drawn beside the level text lv, which
// may be wider than the room the card leaves for it.
func (k rosterCard) nameRoom(lv string, f fontSet) int {
	return min(k.name.Dx(), k.level.Max.X-f.small.width(lv)-4-k.name.Min.X)
}

// tonicLayout is the picker of the Party monster to use a healing or reviving item on, from
// the battle Bag or the overworld Bag: Party's monster cards, in party order, under a
// heading and beside Back, with the item's icon, count and description below them where
// Party shows the selected monster's summary and actions.
type tonicLayout struct {
	heading, back, icon, count, desc, notice image.Rectangle
	cards                                    []rosterCard
}

func tonicHeading(item game.Item) string { return "Use a " + item.Name + " on" }

func tonicCount(item game.Item, n int) string { return item.Name + " " + ownedItems(n) }

// tonicGeometry lays the picker for item out on rosterGeometry's whole-party page.
func tonicGeometry(l layout, item game.Item, f fontSet) tonicLayout {
	g := rosterGeometry(l, game.PartyMax, true, f)
	t := tonicLayout{back: g.back, notice: g.notice, cards: g.cards[:game.PartyMax]}
	t.heading = image.Rect(g.tabs[0].Min.X, g.tabs[0].Min.Y, g.back.Min.X-4, g.tabs[0].Max.Y)
	info := g.summary.Union(g.actions)
	t.icon = box(info.Min.X, info.Min.Y+(info.Dy()-16)/2, 16, 16)
	text := image.Rect(t.icon.Max.X+5, info.Min.Y, info.Max.X, info.Max.Y)
	count := f.body.width(tonicCount(item, game.ItemStackMax))
	if desc := f.small.width(item.Description()); text.Dx() >= count+8+desc {
		middle := text.Min.Y + text.Dy()/2
		t.count = image.Rect(text.Min.X, middle-f.body.line()/2, text.Min.X+count, middle-f.body.line()/2+f.body.line())
		t.desc = image.Rect(t.count.Max.X+8, middle-f.small.line()/2, text.Max.X, middle-f.small.line()/2+f.small.line())
	} else {
		t.count = box(text.Min.X, text.Min.Y, text.Dx(), f.body.line())
		t.desc = image.Rect(text.Min.X, t.count.Max.Y, text.Max.X, text.Max.Y)
	}
	return t
}

// bagItems are the battle Bag's items by index: all of them in a wild battle, and only
// those used on the rider's own monsters otherwise.
func bagItems(wild bool) []int {
	var items []int
	for j, item := range game.Items {
		if wild || item.Usable() {
			items = append(items, j)
		}
	}
	return items
}

// itemInfoLabel is the battle Bag's last cell, which lists what each item does.
const itemInfoLabel = "Item info"

// bagCells are the battle Bag's cells: one for each of bagItems, then Item info. They
// share the moves' two-by-two grid when it has room. A wild battle's five items take two
// rows of three, Snare, Grip Snare and Tonic then Buff Tonic, Cordial and Item info, each
// cell as wide as its text needs and the rest shared out; where three don't fit a row,
// three rows of two.
func bagCells(controls image.Rectangle, labels []string, wild bool, f fontSet) []image.Rectangle {
	items := bagItems(wild)
	grid := battleControls(controls, 2, 2, labels, f).cells
	if len(items) < len(grid) {
		return append(grid[:len(items):len(items)], grid[len(grid)-1])
	}
	h := grid[0].Dy()
	need := make([]int, len(items)+1)
	for i, j := range items {
		name, detail := game.Items[j].Name, ownedItems(game.ItemStackMax)
		nw, dw := f.title.width(name), f.small.width(detail)
		need[i] = nw + 6 + dw + 2*(buttonPad+3)
		if _, _, ok := cellText(box(0, 0, max(nw, dw)+2*buttonPad, h), name, detail, f); ok {
			need[i] = min(need[i], max(nw, dw)+2*buttonPad)
		}
	}
	need[len(items)] = f.title.width(itemInfoLabel) + 2*buttonPad + 2
	row := image.Rect(grid[0].Min.X, grid[0].Min.Y, grid[1].Max.X, grid[0].Max.Y)
	first := 3
	if rowNeed(need[:first]) > row.Dx() || rowNeed(need[first:]) > row.Dx() {
		cells := battleControls(controls, 2, 3, labels, f).cells
		return append(cells[:len(items):len(items)], cells[len(cells)-1])
	}
	cells := fitRow(row, need[:first], cellGap)
	return append(cells, fitRow(row.Add(image.Pt(0, grid[2].Min.Y-row.Min.Y)), need[first:], cellGap)...)
}

// rowNeed is the width of a row of cells each as wide as need, cellGap apart.
func rowNeed(need []int) int {
	width := (len(need) - 1) * cellGap
	for _, w := range need {
		width += w
	}
	return width
}

// itemTargets is which party slots item can be used on, by the server's rule.
func itemTargets(item game.Item, party []game.Monster) []bool {
	ok := make([]bool, len(party))
	for i, m := range party {
		ok[i] = item.CanUse(m)
	}
	return ok
}

// battleBack is the battle sub-menu that Back or Escape returns to from sub. Leaving the
// item picker this way sends nothing, so it spends neither the item nor the turn.
func battleBack(sub string) string {
	if sub == "item-info" || sub == "tonic" {
		return "items"
	}
	return "moves"
}

// profileLayout is a monster's profile, opened from its card in Party or Storage: a title
// row with Back and, when the profile is taller than the menu, scroll buttons; the view the
// profile scrolls in; and under it the monster's actions and the menu notice. The profile's
// own rectangles are where they are at scroll 0: who the monster is, its HP and XP, its
// moves and where it came from, in one column, or with the moves in a second column on
// wide menus.
type profileLayout struct {
	title, up, down, back     image.Rectangle
	view, actions, notice     image.Rectangle
	sprite, name, level, kind image.Rectangle
	hp, xp                    profileGauge
	movesTitle                image.Rectangle
	moves                     []profileMove
	originTitle, origin       image.Rectangle
	// height is the profile's height from the top of view.
	height int
}

// profileGauge is a labeled bar with its numbers on the right above it.
type profileGauge struct{ label, value, bar image.Rectangle }

// profileMove is a move's row: its type emblem, name and PP, then its type and power.
type profileMove struct{ row, emblem, name, pp, detail image.Rectangle }

const (
	profileTitle                   = "Monster profile"
	scrollUpLabel, scrollDownLabel = "↑", "↓"
	profileSpriteW, profileSpriteH = 64, 56
	profileBarHeight               = 7
	profileColumnGap               = 10
)

// profileGeometry lays out the profile of a monster with the given number of moves and
// origin text.
func profileGeometry(l layout, moves int, origin string, f fontSet) profileLayout {
	r := l.menu.Inset(7)
	g := profileLayout{back: backButton(r)}
	actions := r.Dx()
	if l.wide {
		// Wide menus put the notice, on two lines, left of the actions.
		actions = max(rowWidth(partyActions, 2, f), f.title.width(addLabel)+2*buttonPad+2)
		g.actions = box(r.Max.X-actions, r.Max.Y-24, actions, 24)
		g.notice = image.Rect(r.Min.X, r.Max.Y-2*f.body.line(), g.actions.Min.X-6, r.Max.Y)
	} else {
		h := partyActionsHeight(actions, f)
		g.notice = box(r.Min.X, r.Max.Y-2*f.body.line(), r.Dx(), 2*f.body.line())
		g.actions = box(r.Min.X, g.notice.Min.Y-2-h, actions, h)
	}
	g.view = image.Rect(r.Min.X, r.Min.Y+27, r.Max.X, min(g.actions.Min.Y, g.notice.Min.Y)-4)

	left, right := g.view, g.view
	if l.wide {
		left.Max.X = left.Min.X + (g.view.Dx()-profileColumnGap)/2
		right.Min.X = left.Max.X + profileColumnGap
	}
	// The sprite, with the name and level, the type, HP and XP beside it.
	y := g.view.Min.Y + 2
	g.sprite = box(left.Min.X, y, profileSpriteW, profileSpriteH)
	side := image.Rect(g.sprite.Max.X+6, y, left.Max.X, y)
	level := f.body.width(levelText(widestLevel))
	// The level shares the name's baseline.
	g.level = box(side.Max.X-level, y+f.title.ascent-f.body.ascent, level, f.body.line())
	g.name = image.Rect(side.Min.X, y, g.level.Min.X-4, y+f.title.line())
	g.kind = box(side.Min.X, g.name.Max.Y+3, side.Dx(), f.body.line())
	g.hp = profileGaugeAt(side, g.kind.Max.Y+4, f)
	g.xp = profileGaugeAt(side, g.hp.bar.Max.Y+4, f)
	bottom := max(g.sprite.Max.Y, g.xp.bar.Max.Y)

	column, y := left, bottom+8
	if l.wide {
		column, y = right, g.view.Min.Y+2
	}
	g.movesTitle = box(column.Min.X, y, column.Dx(), f.title.line())
	y = g.movesTitle.Max.Y + 2
	for range moves {
		row := box(column.Min.X, y, column.Dx(), 2+f.title.line()+f.small.line())
		k := profileMove{row: row}
		baseline := row.Min.Y + 2 + f.title.ascent
		k.emblem = box(row.Min.X+4, baseline+1-emblemBox, emblemBox, emblemBox)
		pp := f.body.width(profilePP(99, 99))
		k.pp = box(row.Max.X-4-pp, baseline-f.body.ascent, pp, f.body.line())
		k.name = image.Rect(k.emblem.Max.X+emblemGap, row.Min.Y+2, k.pp.Min.X-4, row.Min.Y+2+f.title.line())
		k.detail = image.Rect(k.name.Min.X, k.name.Max.Y, row.Max.X-4, k.name.Max.Y+f.small.line())
		g.moves = append(g.moves, k)
		y = row.Max.Y + 2
	}
	moveBottom := y - 2

	column, y = left, moveBottom+8
	if l.wide {
		y = bottom + 6 // so that a two-line origin fits beside four moves
	}
	g.originTitle = box(column.Min.X, y, column.Dx(), f.title.line())
	g.origin = box(column.Min.X, g.originTitle.Max.Y+2, column.Dx(), max(1, len(f.body.wrap(origin, column.Dx())))*f.body.line())
	g.height = max(moveBottom, g.origin.Max.Y) + 2 - g.view.Min.Y

	title := g.back.Min.X - 4
	if g.height > g.view.Dy() {
		w := max(24, f.title.width(scrollUpLabel)+2*buttonPad+2, f.title.width(scrollDownLabel)+2*buttonPad+2)
		g.down = box(g.back.Min.X-4-w, r.Min.Y, w, 23)
		g.up = box(g.down.Min.X-2-w, r.Min.Y, w, 23)
		title = g.up.Min.X - 4
	}
	g.title = image.Rect(r.Min.X, r.Min.Y, title, r.Min.Y+23)
	return g
}

func profileGaugeAt(column image.Rectangle, y int, f fontSet) profileGauge {
	// The small label shares the numbers' baseline.
	label := f.small.width("XP to " + levelText(widestLevel))
	return profileGauge{
		label: box(column.Min.X, y+f.body.ascent-f.small.ascent, label, f.small.line()),
		value: image.Rect(column.Min.X+label+2, y, column.Max.X, y+f.body.line()),
		bar:   box(column.Min.X, y+f.body.line()+1, column.Dx(), profileBarHeight),
	}
}

// maxScroll is how far the profile scrolls before its end shows.
func (g profileLayout) maxScroll() int { return max(0, g.height-g.view.Dy()) }

// scrollStep is how far a scroll button, Page Up or Page Down moves the profile.
func (g profileLayout) scrollStep() int { return max(16, g.view.Dy()*2/3) }

func profilePP(pp, total int) string { return fmt.Sprintf("PP %d/%d", pp, total) }

// profileMoveDetail is a move's type and power; moves that deal no damage have none.
func profileMoveDetail(mv game.Move) string {
	power := "—"
	if mv.Power > 0 {
		power = fmt.Sprint(mv.Power)
	}
	return game.Elements[mv.Type] + " · Power " + power
}

// profileXP labels the XP gauge with the level it leads to and its numbers.
func profileXP(m game.Monster) (label, value string) {
	return "XP to " + levelText(m.Level+1), hpNumbers(m.XP, m.NextXP())
}

// originText says where a monster came from. Monsters saved before origins were recorded,
// or from a map that no longer exists, have an unknown origin.
func originText(o game.Origin) string {
	known := o.Map >= 0 && o.Map < len(game.World)
	switch {
	case o.Kind == game.OriginCaught && known:
		return "Caught on " + game.World[o.Map].Name
	case o.Kind == game.OriginStarter && known:
		return "Starter chosen in " + game.World[o.Map].Name
	case o.Kind == game.OriginTraded && o.From != "":
		return "Traded from " + o.From
	}
	return "Origin unknown"
}

// accountRects are the account menu's controls. fields is where the rider and Discord
// names go and text is the paragraph about saving.
type accountRects struct {
	fields, diagnostics, text, credits, logout image.Rectangle
}

// accountFieldsHeight is the height of the two labelled account fields.
func accountFieldsHeight(f fontSet) int { return 2 * (f.small.line() + 1 + f.body.line() + 8) }

// accountLayout stacks the account menu in portrait. Landscape is too short for the stack,
// so its buttons form a column on the right, beside the fields and text.
func accountLayout(r image.Rectangle, y, notice int, wide bool, f fontSet) accountRects {
	bottom := r.Max.Y - 34 - notice
	fields := accountFieldsHeight(f)
	if wide {
		w := (r.Dx() - 8) / 2
		x := r.Max.X - w
		return accountRects{
			fields:      box(r.Min.X, y, w, fields),
			text:        box(r.Min.X, y+fields, w, max(0, bottom+32-y-fields)),
			diagnostics: box(x, bottom-54, w, 24),
			credits:     box(x, bottom-26, w, 24),
			logout:      box(x, bottom+4, w, 28),
		}
	}
	return accountRects{
		fields:      box(r.Min.X, y, r.Dx(), fields),
		diagnostics: box(r.Min.X, y+fields, r.Dx(), 24),
		text:        box(r.Min.X, y+fields+28, r.Dx(), max(0, bottom-30-y-fields-28)),
		credits:     box(r.Min.X, bottom-26, r.Dx(), 24),
		logout:      box(r.Min.X, bottom+4, r.Dx(), 28),
	}
}

const accountText = "Your rider, monsters and badges are saved to this Discord account. Sign in with it on any device to continue."

// guestAccountText is the guest's account text, beside the Link Discord button.
const guestAccountText = "Saved only in this browser. Link Discord to play anywhere and keep it if cookies are cleared. Guests idle for 30 days are deleted."

// The overworld's Menu button opens the main menu, whose destinations are these.
const menuLabel = "Menu"

// monstersLabel names the overworld button that opens the Party and Storage screen.
const monstersLabel = "Monsters"

// mainMenuLabels name Menu's destinations in reading order, and mainMenuIcons their icons.
var (
	mainMenuLabels = []string{"Monsters caught", "Duels", "Moves", "Guide", "Settings"}
	mainMenuIcons  = []string{"collection", "duel", "spark", "book", "gear"}
)

// progressLabels name the rows of Menu's Progress panel, in game.Completion.Tallies order,
// and progressIcons their icons.
var (
	progressLabels = [4]string{"Monsters caught", "Gyms defeated", "Areas explored", "Player victories"}
	progressIcons  = [4]string{"collection", "badge", "map", "trophy"}
)

const progressTitle = "Progress"

var rivalOrders = []string{"Recent", "Most", "Win %"}

// mainMenuRects is Menu below its title: the destinations' buttons in mainMenuLabels order,
// and the Progress panel with its tab, its "12% complete" heading and a row per category.
type mainMenuRects struct {
	buttons                 []image.Rectangle
	panel, tab, heading     image.Rectangle
	rows                    [4]progressRow
	buttonHeight, rowHeight int
}

// progressRow is a category of the Progress panel: its icon beside a line with the name on
// the left and the count on the right, and a bar below the line.
type progressRow struct{ icon, text, bar image.Rectangle }

const (
	// Menu's destination buttons are between these heights.
	menuButtonMin, menuButtonMax = 32, 48
	progressPad, progressBarH    = 8, 6
	// progressIconW is the column the rows' icons are centered in.
	progressIconW = 14
)

// progressMin is the smallest height of the Progress panel that fits its contents.
func progressMin(f fontSet) int {
	return progressTabH(f)/2 + 4 + 2*f.title.cap + 6 + 4*progressRowH(f) + 3*3 + 5
}

func progressTabH(f fontSet) int { return f.title.line() + 6 }

func progressRowH(f fontSet) int { return f.title.line() + 1 + progressBarH }

// panelTab is a tab w by h centered on the top edge of panel, as Progress and the first
// partner picker's Type advantage have.
func panelTab(panel image.Rectangle, w, h int) image.Rectangle {
	return box(panel.Min.X+(panel.Dx()-w)/2, panel.Min.Y-h/2, w, h)
}

// mainMenuLayout places Menu: its destinations in a grid of two columns, the last spanning
// both, and the Progress panel below them down to the bottom, its tab on its top edge.
// Landscape puts the buttons in a column on the left and the panel on the right. The panel
// spreads its contents evenly over its height.
func mainMenuLayout(r image.Rectangle, y int, wide bool, f fontSet) mainMenuRects {
	const gap, space = 4, 8
	n := len(mainMenuLabels)
	rows := (n + 1) / 2
	tabH := progressTabH(f)
	var g mainMenuRects
	var area image.Rectangle
	if wide {
		half := (r.Dx() - 10) / 2
		g.buttonHeight = min(menuButtonMax, (r.Max.Y-y-(rows-1)*gap)/rows)
		area = box(r.Min.X, y, half, rows*g.buttonHeight+(rows-1)*gap)
		g.panel = image.Rect(r.Max.X-half, y+tabH/2, r.Max.X, r.Max.Y)
	} else {
		free := r.Max.Y - y - (rows-1)*gap - space - tabH/2 - progressMin(f)
		g.buttonHeight = max(menuButtonMin, min(menuButtonMax, free/rows))
		area = box(r.Min.X, y, r.Dx(), rows*g.buttonHeight+(rows-1)*gap)
		g.panel = image.Rect(r.Min.X, area.Max.Y+space+tabH/2, r.Max.X, r.Max.Y)
	}
	w := (area.Dx() - gap) / 2
	for i := range n {
		b := box(area.Min.X+i%2*(area.Dx()-w), area.Min.Y+i/2*(g.buttonHeight+gap), w, g.buttonHeight)
		if i == n-1 && n%2 == 1 {
			b.Max.X = area.Max.X
		}
		g.buttons = append(g.buttons, b)
	}
	g.tab = panelTab(g.panel, f.title.width(progressTitle)+16, tabH)
	// The six gaps above the heading, below it, between rows and below the last row share
	// the room the contents leave.
	g.rowHeight = progressRowH(f)
	each := max(0, g.panel.Dy()-progressMin(f)) / 6
	top := g.panel.Min.Y + tabH/2 + 4 + each
	x, right := g.panel.Min.X+progressPad, g.panel.Max.X-progressPad
	g.heading = image.Rect(x, top, right, top+2*f.title.cap)
	top = g.heading.Max.Y + 6 + each
	for i := range g.rows {
		text := image.Rect(x+progressIconW+5, top, right, top+f.title.line())
		g.rows[i] = progressRow{
			icon: box(x, top, progressIconW, g.rowHeight),
			text: text,
			bar:  box(text.Min.X, text.Max.Y+1, text.Dx(), progressBarH),
		}
		top += g.rowHeight + 3 + each
	}
	return g
}

// menuFace is where a Menu button's icon and label go: the icon left of the label, which
// wraps onto more lines when the button is too narrow for one, centered together on the
// button's face. text is the lines' boxes, one title line tall each.
type menuFace struct {
	icon  image.Rectangle
	lines []string
	text  image.Rectangle
}

func menuButtonFace(r image.Rectangle, icon, label string, f fontSet) menuFace {
	face := image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Max.Y-2)
	s := iconSize(icon)
	lines := f.title.wrap(label, labelRoom(face)-s.X-2*iconGap)
	w := 0
	for _, line := range lines {
		w = max(w, f.title.width(line))
	}
	x := face.Min.X + (face.Dx()-s.X-2*iconGap-w)/2
	capH := (len(lines)-1)*f.title.line() + f.title.cap
	capTop := face.Min.Y + (face.Dy()-capH+1)/2
	return menuFace{
		icon:  box(x, face.Min.Y+(face.Dy()-s.Y)/2, s.X, s.Y),
		lines: lines,
		text:  box(x+s.X+2*iconGap, capTop-(f.title.ascent-f.title.cap), w, len(lines)*f.title.line()),
	}
}

// settingsLabels name the settings menu's rows; each also shows its current value.
var settingsLabels = []string{"Sound", "Battle speed", "Battle text", "On-screen D-pad", "Appearance", "My profile", "Account"}

// settingsLayout stacks the settings rows in portrait, and puts the preferences and the
// rider's own pages in two columns in landscape.
func settingsLayout(r image.Rectangle, y int, wide bool) []image.Rectangle {
	const h, gap = 32, 5
	var out []image.Rectangle
	if wide {
		half := (r.Dx() - 10) / 2
		for i := range settingsLabels {
			x, row := r.Min.X, i
			if i >= 4 {
				x, row = r.Max.X-half, i-4
			}
			out = append(out, box(x, y+row*(h+gap), half, h))
		}
		return out
	}
	for i := range settingsLabels {
		out = append(out, box(r.Min.X, y+i*(h+gap), r.Dx(), h))
	}
	return out
}

// Guide reference text: the keyboard, then touch controls and where things are.
const (
	keyboardHelp = "Keyboard: arrows or WASD move, E interacts, T emotes, Enter confirms or reads on, Tab picks a button, Esc goes back. M opens the map, P your monsters and B the bag."
	touchHelp    = "Touch: the D-pad moves and Interact acts on what you face. Emote shows a phrase. The top bar's map button opens the map. Menu holds Monsters caught, Duels, Moves and Progress. The gear opens Settings for sound, battle speed, battle text and the D-pad."
)

// guideLayout places the guide's controls reference and, below it, the badge grid: a
// type emblem and name for each badge, in as many columns as fit.
func guideLayout(r image.Rectangle, y int, f fontSet) (keyboard, touch image.Rectangle, badgesTitle int, badges []image.Rectangle) {
	height := func(s string) int { return len(f.body.wrap(s, r.Dx())) * f.body.line() }
	keyboard = box(r.Min.X, y, r.Dx(), height(keyboardHelp))
	touch = box(r.Min.X, keyboard.Max.Y+4, r.Dx(), height(touchHelp))
	badgesTitle = touch.Max.Y + 6
	w := 0
	for _, name := range game.BadgeNames {
		w = max(w, emblemWidth(f.small, name)+6)
	}
	columns := max(1, min(4, r.Dx()/w))
	w = r.Dx() / columns
	top := badgesTitle + f.title.line() + 2
	for j := range game.BadgeNames {
		badges = append(badges, box(r.Min.X+j%columns*w, top+j/columns*f.small.line(), w, f.small.line()))
	}
	return
}

// rivalTabs are the rival list's sort buttons, right of its title: 56 pixels each where
// there is room, and narrower, though never narrower than their labels, where there isn't.
func rivalTabs(list image.Rectangle, f fontSet) []image.Rectangle {
	w := min(3*56+2*2, list.Dx()-f.title.width("Rivals")-6)
	return labelRow(box(list.Max.X-w, list.Min.Y, w, 20), rivalOrders, 2, f)
}

// riderColumns splits a rider's menu into its details and the controls below them. Landscape
// is too short to stack them, so the controls sit in a column to the right instead.
func riderColumns(r image.Rectangle, y, details int, wide bool) (info, side image.Rectangle) {
	if wide {
		half := (r.Dx() - 10) / 2
		return box(r.Min.X, y, half, r.Max.Y-y), box(r.Max.X-half, y, half, r.Max.Y-y)
	}
	return box(r.Min.X, y, r.Dx(), details), box(r.Min.X, y+details, r.Dx(), r.Max.Y-y-details)
}

func atlasInfoGeometry(r, chart image.Rectangle, wide, flying bool) (info, travel image.Rectangle) {
	info = box(r.Min.X, chart.Max.Y+4, r.Dx(), 68)
	if wide {
		info = box(chart.Max.X+5, chart.Min.Y, r.Max.X-chart.Max.X-5, chart.Dy()-56)
	}
	if flying {
		if wide {
			travel = box(info.Min.X, info.Max.Y-16, info.Dx(), 21)
			info.Max.Y = travel.Min.Y - 2
		} else {
			travel = box(r.Max.X-79, r.Max.Y-28, 79, 24)
		}
	}
	return
}

func atlasTools(r, info image.Rectangle, wide, flying bool) [4]image.Rectangle {
	x, y := info.Min.X, r.Max.Y-28
	if flying && !wide {
		return [4]image.Rectangle{
			box(x, y, 52, 24), box(x+55, y, 20, 24),
			box(x+78, y, 20, 24), box(x+101, y, 33, 24),
		}
	}
	lx, ly := x+117, y
	if wide {
		y -= 26
		lx = x
	}
	return [4]image.Rectangle{
		box(x, y, 57, 24), box(x+60, y, 25, 24),
		box(x+88, y, 25, 24), box(lx, ly, 71, 24),
	}
}

func atlasChart(l layout) image.Rectangle {
	r := l.menu.Inset(6)
	if l.wide {
		return box(r.Min.X, r.Min.Y+27, r.Dx()-164, r.Dy()-29)
	}
	return box(r.Min.X, r.Min.Y+27, r.Dx(), r.Dy()-134)
}

// The map key names atlas-icons.png's icons in order, then the colours of the regional or
// Local map.
var (
	legendIcons    = [...]string{"Healing", "Shop", "Gym / badge missing", "Trainer", "Route exit", "Building entrance", "Guide", "You are here", "Badge earned", "Other rider"}
	regionSwatches = []string{"Visited", "Unvisited"}
	localSwatches  = []string{"Road / path", "Walkable", "Water", "Building"}
)

type legendEntry struct {
	mark  image.Point // The centre of the icon or colour swatch.
	label image.Rectangle
	text  string
}

// legendGeometry lays the map key out in r: the icons, then the regional or Local map's
// swatches. A key wide enough for two columns shortens two icon names to fit.
func legendGeometry(r image.Rectangle, local bool, f fontSet) (icons, swatches []legendEntry) {
	labels, n := legendIcons, 1
	if r.Dx() >= 190 {
		n = 2
		labels[2], labels[5] = "Gym", "Entrance"
	}
	entry := func(i, y, pitch, columns int, text string) legendEntry {
		x := r.Min.X + 12 + i%columns*(r.Dx()/columns)
		y += i / columns * pitch
		return legendEntry{image.Pt(x, y), box(x+10, y-7, f.body.width(text), 14), text}
	}
	for i, label := range labels {
		icons = append(icons, entry(i, r.Min.Y+16, 18, n, label))
	}
	y := r.Min.Y + 16 + (len(labels)+n-1)/n*18
	keys, columns := regionSwatches, 1
	if local {
		keys, columns = localSwatches, n
	}
	for i, label := range keys {
		swatches = append(swatches, entry(i, y, 17, columns, label))
	}
	return icons, swatches
}

const onlineRowHeight = 59

func onlineRiderGeometry(r image.Rectangle, y, i int, wide bool) (row, travel image.Rectangle) {
	columns, width := 1, r.Dx()
	if wide {
		columns, width = 2, (width-6)/2
	}
	x, y := r.Min.X+i%columns*(width+6), y+i/columns*onlineRowHeight
	return box(x, y, width, 34), box(x+44, y+34, width-44, 21)
}

func profileTravel(side image.Rectangle) image.Rectangle {
	return box(side.Min.X, side.Min.Y, side.Dx(), 24)
}

// Directory pages keep a fixed number of riders when turned between orientations.
const directoryPageSize = 4

type directoryLayout struct {
	online, all, refresh image.Rectangle
	rows                 [directoryPageSize]image.Rectangle
	prev, page, next     image.Rectangle
}

func directoryGeometry(r image.Rectangle, y, bottom int, wide bool) directoryLayout {
	g := directoryLayout{
		online:  box(r.Min.X, y, 61, 25),
		all:     box(r.Min.X+65, y, 80, 25),
		refresh: box(r.Max.X-65, y, 65, 25),
		prev:    box(r.Min.X, bottom-26, 60, 26),
		page:    box(r.Min.X+64, bottom-26, r.Dx()-128, 26),
		next:    box(r.Max.X-60, bottom-26, 60, 26),
	}
	columns, gap := 1, 6
	if wide {
		columns = 2
	}
	width := (r.Dx() - (columns-1)*gap) / columns
	for i := range g.rows {
		g.rows[i] = box(r.Min.X+i%columns*(width+gap), y+31+i/columns*39, width, 36)
	}
	return g
}

// directoryText is where a directory row's text starts, right of the rider's preview, and
// how wide it can be.
func directoryText(row image.Rectangle) (x, room int) {
	x = row.Min.X + 44
	return x, row.Max.X - x - 5
}

// nameplateWidth is the width of a nameplate around text of the given width, drawn with
// each font pixel n pixels across.
func nameplateWidth(text, n int) int { return n * (text + 4) }

// Rider menu heights: the rider's name and badges, and the profile's collection and record.
const (
	riderHeader   = 40
	profileHeader = riderHeader + 9
	profileStats  = 65
)

// Menus have a title on the left and Back on the right of their first row.
const backWidth = 49

func backButton(r image.Rectangle) image.Rectangle {
	return box(r.Max.X-backWidth, r.Min.Y, backWidth, 23)
}

// guideHelp is the guide's link to the How to play page, left of Back.
func guideHelp(r image.Rectangle, f fontSet) image.Rectangle {
	w := f.title.width(helpLabel) + 2*buttonPad + 2
	return box(r.Max.X-backWidth-4-w, r.Min.Y, w, 23)
}

const helpLabel = "How to play"

// emblemBox is the size of a type emblem image: its glyph and a 1-pixel outline. Text
// that follows an emblem starts emblemGap pixels after it.
const emblemBox, emblemGap = game.EmblemSize + 2, 3

// emblemWidth is the width of a type emblem followed by s.
func emblemWidth(m *fontMetrics, s string) int { return emblemBox + emblemGap + m.width(s) }

// typeName is how a tooltip names an element.
func typeName(e game.Element) string { return game.Elements[e] + " type" }

// battleCards are the battle HUD's status cards in a scene of the given size: the
// player's monster's at the bottom right, then the opponent's at the top left.
func battleCards(scene image.Point) [2]image.Rectangle {
	return [2]image.Rectangle{box(scene.X-113, scene.Y-50, 108, 45), box(5, 5, 108, 40)}
}

// cardHeader lays out a status card's first line: the type emblem, then the name, fitted
// so it stops short of the level at the right. Glyphs and capitals share the baseline.
func cardHeader(card image.Rectangle, name, level string, f fontSet) (emblem image.Rectangle, nameX int, fitted string, levelX int) {
	baseline := card.Min.Y + 16
	emblem = box(card.Min.X+5, baseline+1-emblemBox, emblemBox, emblemBox)
	nameX = emblem.Max.X + 2
	levelX = card.Max.X - 6 - f.small.width(level)
	return emblem, nameX, f.title.fit(name, levelX-4-nameX), levelX
}

// caughtBadge is where the opponent's card checks off a species the rider has caught
// before: on the type emblem's top right corner, like a badge, short of the name and inside
// the card's frame, so the card keeps its size and every name still fits.
func caughtBadge(emblem image.Rectangle) image.Rectangle {
	return box(emblem.Max.X-caughtSize+2, emblem.Min.Y-4, caughtSize, caughtSize)
}

// battleEmblem is the area, in UI pixels, that answers a tap or hover on a battle card's
// emblem: the emblem with a margin, since it is smaller than a fingertip.
func battleEmblem(scene image.Rectangle, side int, f fontSet) image.Rectangle {
	emblem, _, _, _ := cardHeader(battleCards(scene.Size())[side], "", "", f)
	return emblem.Add(scene.Min).Inset(-4)
}

// riderActions are a nearby rider's menu buttons, from the top of its controls column:
// View trainer profile, Offer to Duel, Offer to Trade, Battle history and Cancel.
func riderActions(side image.Rectangle) [5]image.Rectangle {
	var b [5]image.Rectangle
	for i := range b {
		b[i] = box(side.Min.X, side.Min.Y+i*riderActionStep, side.Dx(), riderActionStep-4)
	}
	return b
}

const riderActionStep = 28

var riderActionLabels = [5]string{"View trainer profile", "Offer to Duel", "Offer to Trade", "Battle history", "Cancel"}

// tradeLayout is a monster trade's review screen: its title and Cancel, a status line
// saying whose turn it is, the monster given and the monster received, stacked in portrait
// and side by side in landscape, and the offer and confirm buttons above the notice.
type tradeLayout struct {
	title, cancel, status image.Rectangle
	cards                 [2]tradeCard // The monster given, then the one received.
	offer, confirm        image.Rectangle
	notice                image.Rectangle
}

// tradeCard is one offered monster: a label naming the side, the sprite with the type
// emblem, name and level beside it, the HP bar and numbers, and up to four moves. Tall
// cards list the moves in a column with their PP under a larger sprite; short ones show
// two columns of move names.
type tradeCard struct {
	card, label, sprite, emblem, name, level, bar, hp image.Rectangle
	scale                                             float64
	moves                                             [4]image.Rectangle
	pp                                                bool
}

var tradeLabels = []string{"Cancel", "Pick monster", "Change offer", "Confirm trade"}

const tradeOfferLabel = "Offer this monster"

func tradeGeometry(l layout, f fontSet) tradeLayout {
	r := l.menu.Inset(7)
	var g tradeLayout
	cancel := max(backWidth, f.title.width("Cancel")+2*buttonPad+2)
	g.cancel = box(r.Max.X-cancel, r.Min.Y, cancel, 23)
	g.title = image.Rect(r.Min.X, r.Min.Y, g.cancel.Min.X-4, r.Min.Y+23)
	lines := 2
	if l.wide {
		lines = 1
	}
	g.notice = box(r.Min.X, r.Max.Y-lines*f.body.line(), r.Dx(), lines*f.body.line())
	g.status = box(r.Min.X, g.title.Max.Y+3, r.Dx(), lines*f.body.line())
	y := g.notice.Min.Y - 4 - 26
	half := (r.Dx() - 6) / 2
	g.offer = box(r.Min.X, y, half, 26)
	g.confirm = image.Rect(r.Max.X-half, y, r.Max.X, y+26)
	top, bottom := g.status.Max.Y+3, y-5
	if l.wide {
		g.cards[0] = tradeCardLines(image.Rect(r.Min.X, top, r.Min.X+half, bottom), f)
		g.cards[1] = tradeCardLines(image.Rect(r.Max.X-half, top, r.Max.X, bottom), f)
	} else {
		h := (bottom - top - 5) / 2
		g.cards[0] = tradeCardLines(box(r.Min.X, top, r.Dx(), h), f)
		g.cards[1] = tradeCardLines(image.Rect(r.Min.X, bottom-h, r.Max.X, bottom), f)
	}
	return g
}

func tradeCardLines(card image.Rectangle, f fontSet) tradeCard {
	k := tradeCard{card: card, scale: .5}
	in := card.Inset(5)
	k.label = box(in.Min.X, in.Min.Y, in.Dx(), f.small.line())
	line := f.small.line()
	for _, s := range []float64{1, .75, .5} {
		if k.label.Dy()+2+int(56*s)+2+4*line <= in.Dy() {
			k.scale, k.pp = s, true
			break
		}
	}
	k.sprite = box(in.Min.X, k.label.Max.Y+2, int(64*k.scale), int(56*k.scale))
	left := k.sprite.Max.X + 5
	baseline := k.sprite.Min.Y + (k.sprite.Dy()-(f.title.cap+5+hpBarHeight))/2 + f.title.cap
	k.emblem = box(left, baseline+1-emblemBox, emblemBox, emblemBox)
	level := f.small.width(levelText(widestLevel))
	k.level = image.Rect(in.Max.X-level, baseline-f.small.ascent, in.Max.X, baseline-f.small.ascent+f.small.line())
	k.name = image.Rect(k.emblem.Max.X+2, baseline-f.title.ascent, k.level.Min.X-4, baseline-f.title.ascent+f.title.line())
	hp := f.small.width(hpNumbers(maxHP(), maxHP()))
	k.bar = image.Rect(left, baseline+5, in.Max.X-hp-4, baseline+5+hpBarHeight)
	numbers := k.bar.Min.Y + (hpBarHeight-f.small.cap)/2 - (f.small.ascent - f.small.cap)
	k.hp = image.Rect(in.Max.X-hp, numbers, in.Max.X, numbers+f.small.line())
	for i := range k.moves {
		if k.pp {
			k.moves[i] = box(in.Min.X, k.sprite.Max.Y+2+i*line, in.Dx(), line)
			continue
		}
		w := (in.Dx() - 6) / 2
		k.moves[i] = box(in.Min.X+i%2*(w+6), k.sprite.Max.Y+2+i/2*line, w, line)
	}
	return k
}

// tradeStatus says whose choice or confirmation a trade is waiting for.
func tradeStatus(t protocol.TradeView) string {
	partner := t.Partner.Name
	switch {
	case t.Initiator && t.Mine == nil:
		return "Pick a monster to offer " + partner + "."
	case t.Theirs == nil:
		return "Waiting for " + partner + " to pick a monster."
	case t.Mine == nil:
		return partner + " offers " + game.Dex[t.Theirs.Species].Name + ". Pick one to give in return, or Cancel."
	case t.Initiator && !t.Confirmed[0]:
		return "Review both monsters, then confirm the trade."
	case t.Initiator:
		return "Waiting for " + partner + " to confirm."
	case !t.Confirmed[1]:
		return "Waiting for " + partner + " to confirm first."
	case !t.Confirmed[0]:
		return partner + " confirmed. Review, then confirm to trade."
	}
	return "Trading..."
}

// tradeCanConfirm is whether the rider can confirm now: both monsters are offered, they
// haven't confirmed yet, and the offering rider confirms first.
func tradeCanConfirm(t protocol.TradeView) bool {
	return t.Mine != nil && t.Theirs != nil && !t.Confirmed[0] && (t.Initiator || t.Confirmed[1])
}

// tradeCanOffer is whether the rider can pick (or change) their monster: the offering
// rider at any time, their partner once they have seen what is offered.
func tradeCanOffer(t protocol.TradeView) bool { return t.Initiator || t.Theirs != nil }

// emoteMenuLayout is the menu of game.Emotes that Emote opens: a panel of one button per
// preset.
type emoteMenuLayout struct {
	panel image.Rectangle
	rows  [len(game.Emotes)]image.Rectangle
}

// emoteMenuGeometry places the emote menu just above the Emote button at from, or below it
// when there's no room above, and always on screen.
func emoteMenuGeometry(l layout, from image.Rectangle, f fontSet) emoteMenuLayout {
	const row, gap, pad = 22, 2, 4
	w := 0
	for _, e := range game.Emotes {
		w = max(w, f.title.width(e)+2*buttonPad+12)
	}
	w += 2 * pad
	h := 2*pad + len(game.Emotes)*row + (len(game.Emotes)-1)*gap
	area := l.bounds.Inset(2)
	y := from.Min.Y - 2 - h
	if y < area.Min.Y {
		y = from.Max.Y + 2
	}
	x := min(max(from.Min.X+(from.Dx()-w)/2, area.Min.X), area.Max.X-w)
	var g emoteMenuLayout
	g.panel = box(x, min(max(y, area.Min.Y), area.Max.Y-h), w, h)
	for i := range g.rows {
		g.rows[i] = box(x+pad, g.panel.Min.Y+pad+i*(row+gap), w-2*pad, row)
	}
	return g
}

// bubbleGeometry is an emote's speech bubble over the rider whose head (or nameplate) top is
// at anchor: a box for text textW wide, the tip of its tail, and the top left of the text. The
// bubble stays inside area, and its tail points at the rider as far as the box allows.
func bubbleGeometry(area image.Rectangle, anchor image.Point, textW int, f fontSet) (bubble image.Rectangle, tip, text image.Point) {
	const tail = 3
	w, h := textW+8, f.small.cap+8
	inside := area.Inset(1)
	x := min(max(anchor.X-w/2, inside.Min.X), inside.Max.X-w)
	y := min(max(anchor.Y-1-tail-h, inside.Min.Y), inside.Max.Y-tail-h)
	bubble = box(x, y, w, h)
	tip = image.Pt(min(max(anchor.X, x+4), bubble.Max.X-5), bubble.Max.Y+tail-1)
	return bubble, tip, image.Pt(x+4, f.small.capTop(bubble))
}

// matchups are the starters' type cycle that the first-partner picker explains.
var matchups = [3][2]game.Element{{game.Fire, game.Grass}, {game.Grass, game.Water}, {game.Water, game.Fire}}

const (
	starterCatch    = "You can catch more monsters of every type as you explore."
	starterReassure = "No wrong choice — pick the one you like."
	starterAdvice   = "Type advantage"
	starterCardH    = 96
	// starterHead is from the top of "The Coastal League" to the top of the cards.
	starterHead = 49
)

// starterLayout is the first-partner picker: the title, the three starter cards with their
// buttons, the Type advantage panel below them, or beside them when the screen is too
// short, and Appearance. smallMatchups draws the matchup lines in the small font.
type starterLayout struct {
	title, subtitle       image.Rectangle
	cards, buttons        [3]image.Rectangle
	advice, tab, divider  image.Rectangle
	matchups              [3]image.Rectangle
	smallMatchups         bool
	catch, reassure       []string
	catchTop, reassureTop int
	appearance            image.Rectangle
}

// matchupWidth is the width of a matchup line such as "Fire beats Grass" with its emblems.
func matchupWidth(m *fontMetrics, pair [2]game.Element) int {
	return 2*(emblemBox+emblemGap) + m.width(game.Elements[pair[0]]) + m.width(" beats ") + m.width(game.Elements[pair[1]])
}

func starterGeometry(r image.Rectangle, f fontSet) starterLayout {
	appearance := box(r.Min.X+10, r.Max.Y-32, 110, 27)
	bottom := appearance.Min.Y - 6
	tabH := f.small.line() + 6
	const gap, pad = 4, 8
	// advice lays out the panel's contents width wide from its top, returning its height.
	advice := func(s *starterLayout, x, top, width int) int {
		m := f.body
		if s.smallMatchups {
			m = f.small
		}
		y := top + tabH + 3
		for i := range s.matchups {
			s.matchups[i] = box(x+pad, y, width-2*pad, m.line())
			y += m.line() + 1
		}
		s.divider = box(x+12, y+2, width-24, 1)
		y += 6
		s.catch, s.catchTop = f.small.wrap(starterCatch, width-8), y
		y += len(s.catch)*f.small.line() + 2
		s.reassure, s.reassureTop = f.small.wrap(starterReassure, width-8), y
		y += len(s.reassure)*f.small.line() + 5
		return y - top
	}
	place := func(s *starterLayout, top int) {
		s.title = box(r.Min.X+10, top+1, r.Dx()-20, 20)
		s.subtitle = box(r.Min.X+10, top+22, r.Dx()-20, 18)
		s.tab = panelTab(s.advice, f.small.width(starterAdvice)+16, tabH)
		for i, c := range s.cards {
			s.buttons[i] = box(c.Min.X+3, c.Min.Y+64, c.Dx()-6, 28)
		}
		s.appearance = appearance
	}
	// Stacked: the panel spans the cards' width below them.
	for _, small := range []bool{false, true} {
		s := starterLayout{smallMatchups: small}
		w := (r.Dx() - 20 - 2*gap) / 3
		h := advice(&s, 0, 0, r.Dx()-20)
		total := starterHead + starterCardH + 8 + h
		if total > bottom-r.Min.Y && !(small && r.Dx() < 368) {
			continue
		}
		top := r.Min.Y + max(0, (bottom-r.Min.Y-total)/2)
		for i := range s.cards {
			s.cards[i] = box(r.Min.X+10+i*(w+gap), top+starterHead, w, starterCardH)
		}
		panelTop := top + starterHead + starterCardH + 8 + tabH/2
		h = advice(&s, r.Min.X+10, panelTop-tabH/2, r.Dx()-20)
		s.advice = image.Rect(r.Min.X+10, panelTop, r.Max.X-10, panelTop+h-tabH/2)
		place(&s, top)
		return s
	}
	// Side by side: the cards, then the panel, centered in a row.
	s := starterLayout{smallMatchups: true}
	w := min(72, (r.Dx()-20-2*gap-8-140)/3)
	width := min(r.Dx()-20-3*w-2*gap-8, 260)
	row := 3*w + 2*gap + 8 + width
	x := r.Min.X + (r.Dx()-row)/2
	h := advice(&s, 0, 0, width)
	rowH := max(starterCardH, h-tabH/2) + tabH/2
	top := r.Min.Y + max(0, (bottom-r.Min.Y-starterHead-rowH)/2)
	cardsTop := top + starterHead + tabH/2
	for i := range s.cards {
		s.cards[i] = box(x+i*(w+gap), cardsTop, w, starterCardH)
	}
	panelX := x + 3*w + 2*gap + 8
	h = advice(&s, panelX, cardsTop-tabH/2, width)
	s.advice = image.Rect(panelX, cardsTop, panelX+width, cardsTop+h-tabH/2)
	place(&s, top)
	return s
}

// The journey screen is the short introduction a new rider sees once, right after choosing
// their first partner: a title, three cards that fade in one after another, and Start exploring.
const (
	journeyTitle = "Your journey begins"
	journeyStart = "Start exploring"
	// journeySlide is how far, in UI pixels, a card rises into place as it fades in.
	journeySlide = 6
)

var (
	journeyHeadings = [3]string{"Duel other trainers", "Explore the world", "Catch and train monsters"}
	journeyBodies   = [3]string{
		"Battle wandering trainers, gym leaders, and other players.",
		"Discover towns, routes, gyms, and new areas.",
		"Find new monsters, build your team, and level them up.",
	}
	journeyIcons = [3]string{"duel", "map", "collection"}
)

// journeyCard is one of the journey screen's cards: the well its icon sits in, and the boxes
// of its heading's and body's wrapped lines, a line tall each.
type journeyCard struct {
	card, well, heading, body image.Rectangle
	headingLines, bodyLines   []string
}

// at is k moved by d.
func (k journeyCard) at(d image.Point) journeyCard {
	k.card, k.well, k.heading, k.body = k.card.Add(d), k.well.Add(d), k.heading.Add(d), k.body.Add(d)
	return k
}

// journeyLayout is the journey screen: the title on a gold tab, the cards with their icons
// drawn iconScale times their size and their bodies in the body font, or the small one, and
// the Start exploring button. Portrait stacks the cards with the icon beside the text;
// landscape puts them in a row with the icon on top and the text centered below it (centered).
type journeyLayout struct {
	title           image.Rectangle
	iconScale       int
	small, centered bool
	cards           [3]journeyCard
	start           image.Rectangle
}

// journeyGeometry lays out the journey screen in the menu panel, as large as it fits: it
// shrinks the body text, then the icons until the screen fits.
func journeyGeometry(l layout, f fontSet) journeyLayout {
	r := l.menu.Inset(8)
	var g journeyLayout
	for _, g = range []journeyLayout{{iconScale: 3}, {iconScale: 3, small: true}, {iconScale: 2, small: true}} {
		g.centered = l.wide
		if g.place(r, f) {
			break
		}
	}
	return g
}

// place lays g out in r and reports whether it fits.
func (g *journeyLayout) place(r image.Rectangle, f fontSet) bool {
	const gap, below, above, buttonH = 6, 6, 8, 32
	pad := 8
	if g.centered {
		pad = 6
	}
	m := f.body
	if g.small {
		m = f.small
	}
	s := 0
	for _, icon := range journeyIcons {
		z := iconSize(icon)
		s = max(s, z.X, z.Y)
	}
	s = g.iconScale*s + 8
	titleH := f.title.line() + 8
	avail := r.Dy() - titleH - below - above - buttonH
	w := r.Dx()
	if g.centered {
		w = min(190, (r.Dx()-2*gap)/3)
	}
	textW := w - 3*pad - s
	if g.centered {
		textW = w - 2*pad
	}
	// text places card i's heading and body from top, at x, and returns their height.
	text := func(i, x, top int) int {
		k := &g.cards[i]
		k.headingLines, k.bodyLines = f.title.wrap(journeyHeadings[i], textW), m.wrap(journeyBodies[i], textW)
		k.heading = box(x, top, textW, len(k.headingLines)*f.title.line())
		k.body = box(x, k.heading.Max.Y+2, textW, len(k.bodyLines)*m.line())
		return k.body.Max.Y - top
	}
	h := 0
	for i := range g.cards {
		if g.centered {
			h = max(h, pad+s+4+text(i, 0, 0)+pad)
		} else {
			h = max(h, max(s, text(i, 0, 0))+2*pad)
		}
	}
	rows := 3
	if g.centered {
		rows = 1
	}
	if rows*h+(rows-1)*gap > avail {
		return false
	}
	natural := h
	h = min(h+24, (avail-(rows-1)*gap)/rows)
	block := titleH + below + rows*h + (rows-1)*gap + above + buttonH
	top := r.Min.Y + (r.Dy()-block)/2
	tw := f.title.width(journeyTitle) + 24
	g.title = box(r.Min.X+(r.Dx()-tw)/2, top, tw, titleH)
	y := g.title.Max.Y + below
	for i := range g.cards {
		k := &g.cards[i]
		if g.centered {
			x := r.Min.X + (r.Dx()-3*w-2*gap)/2 + i*(w+gap)
			k.card = box(x, y, w, h)
			k.well = box(x+(w-s)/2, y+(h-natural)/2+pad, s, s)
			text(i, x+pad, k.well.Max.Y+4)
		} else {
			k.card = box(r.Min.X, y, w, h)
			k.well = box(r.Min.X+pad, y+(h-s)/2, s, s)
			th := text(i, 0, 0)
			text(i, k.well.Max.X+pad, y+(h-th)/2)
			y += h + gap
		}
	}
	if g.centered {
		y += h + gap
	}
	bw := min(r.Dx(), max(150, f.title.width(journeyStart)+48))
	g.start = box(r.Min.X+(r.Dx()-bw)/2, y-gap+above, bw, buttonH)
	return true
}
