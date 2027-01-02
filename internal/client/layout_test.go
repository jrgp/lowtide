package client

import (
	"cmp"
	"fmt"
	"image"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
	"lowtide/internal/scenery"
)

// viewports are CSS pixel sizes from phones to ultrawide monitors.
var viewports = []image.Point{
	{390, 844}, {844, 390}, {768, 1024}, {1024, 768}, {1280, 720}, {1920, 1080}, {2560, 1080},
	{320, 568}, {568, 320}, {360, 740}, {740, 360}, {1366, 768}, {1080, 1920}, {1280, 800},
	// Squarer and wider shapes: tablets, square and narrow desktop windows, ultrawide.
	{800, 800}, {1000, 900}, {900, 1000}, {820, 1180}, {1180, 820}, {600, 900}, {3440, 1440},
	// The longest shapes: 32:9 monitors and very tall, narrow windows.
	{3840, 1080}, {5120, 1440}, {360, 1000}, {300, 900}, {900, 1200},
}

func testFonts() fontSet {
	title, body, small := titleSpec.metrics(), bodySpec.metrics(), smallSpec.metrics()
	return fontSet{&title, &body, &small}
}

func eachLayout(t *testing.T, test func(t *testing.T, l layout, f fontSet)) {
	f := testFonts()
	for _, v := range viewports {
		t.Run(fmt.Sprintf("%dx%d", v.X, v.Y), func(t *testing.T) {
			w, h := uiSize(v.X, v.Y)
			test(t, screenLayout(w, h, f, false), f)
		})
	}
}

// eachOverworld is eachLayout with the D-pad both shown and hidden; only the overworld
// uses the compact layout.
func eachOverworld(t *testing.T, test func(t *testing.T, l layout, f fontSet)) {
	f := testFonts()
	for _, v := range viewports {
		for _, compact := range []bool{false, true} {
			t.Run(fmt.Sprintf("%dx%d compact=%v", v.X, v.Y, compact), func(t *testing.T) {
				w, h := uiSize(v.X, v.Y)
				test(t, screenLayout(w, h, f, compact), f)
			})
		}
	}
}

// separate asserts that every rectangle lies in area and that none overlap.
func separate(t *testing.T, area image.Rectangle, rects map[string]image.Rectangle) {
	t.Helper()
	for name, r := range rects {
		assert.False(t, r.Empty(), "%s is empty", name)
		assert.True(t, r.In(area), "%s %v is outside %v", name, r, area)
		for other, o := range rects {
			if name < other {
				assert.False(t, r.Overlaps(o), "%s %v overlaps %s %v", name, r, other, o)
			}
		}
	}
}

// fits asserts that a button label fits inside the button.
func fits(t *testing.T, f fontSet, r image.Rectangle, label string) {
	t.Helper()
	assert.LessOrEqual(t, f.title.width(label), labelRoom(r), "%q in %v", label, r)
}

func TestNicknameControlsFit(t *testing.T) {
	eachLayout(t, func(t *testing.T, l layout, f fontSet) {
		g := customizationGeometry(l)
		separate(t, l.menu, map[string]image.Rectangle{"edit": g.edit, "reset": g.reset, "feedback": g.feedback})
		fits(t, f, g.edit, "Edit nickname")
		fits(t, f, g.reset, "Use Discord")
		if l.wide {
			assert.False(t, g.look.Overlaps(g.name))
		}
	})
}

// target asserts that a control is large enough to tap.
func target(t *testing.T, name string, r image.Rectangle) {
	t.Helper()
	assert.GreaterOrEqual(t, r.Dx(), 20, "%s is too narrow", name)
	assert.GreaterOrEqual(t, r.Dy(), 20, "%s is too short", name)
}

func TestItemListLayout(t *testing.T) {
	small := smallSpec.metrics()
	for _, item := range game.Items {
		for _, r := range item.Description() {
			_, ok := small.measure.GlyphAdvance(r)
			require.True(t, ok, "%q description has an unsupported glyph %q", item.Name, r)
		}
	}
	eachLayout(t, func(t *testing.T, l layout, f fontSet) {
		for _, mode := range []string{"shop", "bag", "item-info"} {
			g := itemListGeometry(l, mode, true, f)
			assert.True(t, g.panel.In(l.menu), "%s panel is outside the menu: %v", mode, g.panel)
			rects := map[string]image.Rectangle{"back": g.back}
			if mode != "item-info" {
				rects["cash"], rects["notice"] = g.cash, g.notice
			}
			for j, row := range g.rows {
				item := game.Items[j]
				rects[item.Name+" icon"] = row.icon
				rects[item.Name+" name"] = row.name
				rects[item.Name+" owned"] = row.owned
				rects[item.Name+" description"] = row.desc
				assert.LessOrEqual(t, f.body.width(item.Name), row.name.Dx())
				assert.LessOrEqual(t, f.small.width(ownedItems(game.ItemStackMax)), row.owned.Dx())
				lines := f.small.wrap(item.Description(), row.desc.Dx())
				assert.Equal(t, item.Description(), strings.Join(lines, " "), "no item text is cut")
				assert.LessOrEqual(t, len(lines)*f.small.line(), row.desc.Dy())
				last := row.owned
				if mode == "shop" {
					rects[item.Name+" buy"] = row.buy
					target(t, item.Name, row.buy)
					fits(t, f, row.buy, purchaseLabel(item))
					assert.Equal(t, g.rows[0].buy.Min.X, row.buy.Min.X)
					assert.LessOrEqual(t, row.buy.Min.X-row.owned.Max.X, 10)
					last = row.buy
				} else {
					assert.True(t, row.buy.Empty())
				}
				if mode == "bag" && l.wide {
					// Items used on no monster leave the Use column empty.
					last = g.rows[2].use
				}
				if mode == "bag" && item.Usable() {
					rects[item.Name+" use"] = row.use
					target(t, item.Name+" use", row.use)
					fits(t, f, row.use, useLabel)
					assert.LessOrEqual(t, row.use.Min.X-row.owned.Max.X, 10)
					last = row.use
				} else {
					assert.True(t, row.use.Empty(), "%s: only the overworld Bag uses items on monsters", mode)
				}
				if l.wide {
					assert.Equal(t, row.name.Min.Y, row.desc.Min.Y)
					assert.Equal(t, g.rows[0].desc.Min.X, row.desc.Min.X)
					assert.LessOrEqual(t, row.desc.Min.X-last.Max.X, 10)
					assert.Less(t, g.panel.Dx(), l.menu.Dx(), "wide inventory stays content-width")
				} else {
					assert.GreaterOrEqual(t, row.desc.Min.Y, last.Max.Y)
				}
			}
			separate(t, g.panel, rects)
		}
		trainer := itemListGeometry(l, "item-info", false, f)
		assert.True(t, trainer.rows[0].desc.Empty() && trainer.rows[1].desc.Empty())
		assert.False(t, trainer.rows[2].desc.Empty() || trainer.rows[3].desc.Empty() || trainer.rows[4].desc.Empty(), "trainer battles list both tonics and the Cordial")
	})
}

func TestDirectoryLayout(t *testing.T) {
	eachLayout(t, func(t *testing.T, l layout, f fontSet) {
		r := l.menu.Inset(7)
		// Two lines of notices leave the least room for the rows.
		r.Max.Y -= 2 * f.body.line()
		g := directoryGeometry(r, r.Min.Y+29, r.Max.Y, l.wide)
		rects := map[string]image.Rectangle{
			"Online": g.online, "All Players": g.all, "Refresh": g.refresh, "« Prev": g.prev, "Next »": g.next,
		}
		for label, r := range rects {
			fits(t, f, r, label)
		}
		for i, row := range g.rows {
			rects[fmt.Sprintf("Rider %d", i+1)] = row
		}
		rects["Page"] = g.page
		separate(t, r, rects)
		for name, control := range rects {
			target(t, name, control)
		}
	})
}

func TestScreenLayoutSeparatesPanels(t *testing.T) {
	eachOverworld(t, func(t *testing.T, l layout, f fontSet) {
		below := image.Rect(0, 24, l.bounds.Max.X, l.bounds.Max.Y)
		separate(t, below, map[string]image.Rectangle{"scene": l.scene, "dialogue": l.dialogue, "controls": l.controls})
		assert.True(t, l.menu.In(below))
		assert.GreaterOrEqual(t, l.scene.Dx(), 200, "the playfield keeps handheld width")
	})
}

func TestStreakLayout(t *testing.T) {
	eachOverworld(t, func(t *testing.T, l layout, f fontSet) {
		details, close, notice := streakGeometry(l)
		target(t, "close", close)
		assert.True(t, details.In(l.menu))
		assert.True(t, close.In(details))
		assert.True(t, notice.In(l.scene))
	})
}

func TestHeaderLayout(t *testing.T) {
	eachLayout(t, func(t *testing.T, l layout, f fontSet) {
		for _, online := range []int{-1, 1, 99, 999} {
			g := headerGeometry(l, f.small, online)
			assert.Equal(t, box(0, 0, l.bounds.Dx(), headerHeight-1), g.bar)
			rects := map[string]image.Rectangle{"streak": g.streak, "online": g.online, "atlas": g.atlas, "settings": g.settings, "sound": g.sound}
			if online < 100 {
				require.False(t, g.logo.Empty(), "%d online keeps the wordmark", online)
			}
			if !g.logo.Empty() {
				rects["logo"] = g.logo
			} else {
				assert.Equal(t, headerMargin, g.streak.Min.X, "the streak takes the wordmark's place")
			}
			if l.wide {
				rects["area"] = g.area
				assert.GreaterOrEqual(t, g.area.Dx(), f.small.width("The Coastal League"), "landscape has room for the area name")
			} else {
				assert.True(t, g.area.Empty(), "portrait has no room for the area name")
			}
			separate(t, g.bar, rects)
			for name, r := range rects {
				// Rectangles share the bar's vertical center; odd and even heights differ by half a pixel.
				assert.InDelta(t, g.bar.Min.Y+g.bar.Max.Y, r.Min.Y+r.Max.Y, 1, "%s %v is off center", name, r)
			}
			for _, name := range []string{"streak", "online", "atlas", "settings", "sound"} {
				target(t, name, rects[name])
			}
			assert.Equal(t, g.settings.Size(), g.sound.Size())
			assert.Equal(t, g.atlas.Size(), g.sound.Size())
			assert.Equal(t, headerMargin, l.bounds.Max.X-g.sound.Max.X)
			assert.True(t, g.dot.In(g.online) && g.label.In(g.online) && !g.dot.Overlaps(g.label))
			assert.LessOrEqual(t, f.small.width(onlineText(max(online, 0))), g.label.Dx(), "%d online isn't truncated", online)
			// Capital letters of the wordmark, online count and area name are centered in the bar.
			for _, text := range []struct {
				m *fontMetrics
				r image.Rectangle
			}{{f.small, g.label}, {f.small, g.area}} {
				if text.r.Empty() {
					continue
				}
				capTop := text.m.capTop(text.r) + text.m.ascent - text.m.cap
				assert.InDelta(t, g.bar.Min.Y+g.bar.Max.Y, 2*capTop+text.m.cap, 1, "text in %v is off center", text.r)
			}
			assert.InDelta(t, g.bar.Min.Y+g.bar.Max.Y, g.dot.Min.Y+g.dot.Max.Y, 1, "connection dot")
		}
		assert.Equal(t, headerGeometry(l, f.small, 1), headerGeometry(l, f.small, 99), "the bar doesn't shift as riders come and go")
	})
}

func TestHeaderNameOpensTheProfile(t *testing.T) {
	eachLayout(t, func(t *testing.T, l layout, f fontSet) {
		g := headerGeometry(l, f.small, 99)
		if !l.wide {
			assert.True(t, headerName(g, f.small.width("Rider 1")).Empty(), "portrait has no room for the name; Menu opens the profile")
			return
		}
		for _, name := range []string{"Al", "Rider 1", "Marisol", strings.Repeat("W", 48)} {
			r := headerName(g, f.small.width(name))
			target(t, name, r)
			assert.GreaterOrEqual(t, r.Dx(), 2*headerIcon, "%q is at least as wide as two header icons", name)
			assert.Equal(t, g.streak.Min.Y, r.Min.Y, "%q is as tall as the header buttons", name)
			assert.Equal(t, g.streak.Max.Y, r.Max.Y)
			assert.Equal(t, g.area.Min.X, r.Min.X+headerNamePad, "the name stays where the area text was")
			separate(t, g.bar, map[string]image.Rectangle{"name": r, "streak": g.streak, "online": g.online, "atlas": g.atlas})
			if text := f.small.width(name); text <= g.area.Dx() {
				assert.GreaterOrEqual(t, r.Inset(headerNamePad).Dx(), text, "%q is shown whole", name)
				assert.LessOrEqual(t, r.Dx(), max(text, 2*headerIcon)+2*headerNamePad, "%q's button hugs the name", name)
			}
		}
	})
}

func TestTooltipStaysOnScreen(t *testing.T) {
	small := smallSpec.metrics()
	eachLayout(t, func(t *testing.T, l layout, _ fontSet) {
		w := small.width("Account settings")
		for _, at := range []image.Point{{0, 0}, {l.bounds.Max.X - 1, 12}, {l.bounds.Max.X - 1, l.bounds.Max.Y - 1}, {120, 120}} {
			r := tooltipBox(l.bounds, at, w, small.cap)
			assert.True(t, r.In(l.bounds), "tooltip at %v: %v", at, r)
			assert.False(t, r.Overlaps(box(at.X, at.Y, 1, 1)), "tooltip at %v covers the pointer", at)
		}
	})
}

func TestOverworldControlsDoNotOverlap(t *testing.T) {
	eachOverworld(t, func(t *testing.T, l layout, f fontSet) {
		p := overworldControls(l, f)
		toggle := hidePadLabel
		if l.compact {
			toggle = showPadLabel
		}
		rects := map[string]image.Rectangle{interactLabel: p.interact, emoteLabel: p.emote, monstersLabel: p.party, "Bag": p.bag, menuLabel: p.menu, toggle: p.toggle}
		if l.compact {
			assert.Equal(t, [4]image.Rectangle{}, p.arrows, "the compact toolbar has no D-pad")
			assert.True(t, p.hub.Empty())
		} else {
			rects["hub"] = p.hub
			for dir, r := range p.arrows {
				rects[fmt.Sprintf("arrow %d", dir)] = r
				target(t, "arrow", r)
			}
		}
		area := l.controls.Inset(2)
		if !l.compact && !l.wide {
			// Hide sits on the panel's lower edge and its target reaches the screen's.
			assert.Equal(t, l.bounds.Max.Y, p.toggle.Max.Y)
			area.Max.Y = l.bounds.Max.Y
		}
		separate(t, area, rects)
		icons := map[string]string{interactLabel: "interact", emoteLabel: "emote", monstersLabel: "party", "Bag": "bag", menuLabel: "menu", showPadLabel: "up"}
		if p.plain {
			icons = nil
		}
		shown := map[string]bool{}
		for _, label := range []string{interactLabel, emoteLabel, monstersLabel, "Bag", menuLabel, toggle} {
			r := rects[label]
			target(t, label, r)
			if label == hidePadLabel {
				assert.LessOrEqual(t, f.small.width(label)+1+iconGap+iconSize("down").X, r.Dx()-8, "Hide fits")
				continue
			}
			// Every button shows its whole label, never its icon alone.
			face := r
			face.Max.Y -= 2
			if g := iconLabelGeometry(face, iconSize(icons[label]), label, f); !g.icon.Empty() {
				m := f.title
				if g.small {
					m = f.small
				}
				glyphs := image.Rect(g.label.Min.X, g.label.Min.Y+m.ascent-m.cap, g.label.Max.X, g.label.Min.Y+m.ascent)
				assert.Equal(t, m.width(label), g.label.Dx(), "%q is whole beside its icon", label)
				assert.True(t, g.icon.In(face.Inset(2)) && glyphs.In(face.Inset(2)), "%q and its icon fit %v: %+v", label, r, g)
				assert.False(t, g.icon.Overlaps(g.label), label)
				shown[label] = true
			} else {
				fits(t, f, r, label)
			}
		}
		for _, label := range []string{emoteLabel, monstersLabel, "Bag", menuLabel, toggle} {
			a, b := rects[label].Size(), p.interact.Size()
			assert.Less(t, a.X*a.Y, b.X*b.Y, "Interact stays the largest button, bigger than %s", label)
		}
		// Emote shows its icon wherever Bag and Menu show theirs, and every action button
		// shows its icon unless the toolbar is plain labels.
		assert.Equal(t, shown["Bag"], shown[emoteLabel], "Emote and Bag show icons alike")
		assert.Equal(t, shown[menuLabel], shown[emoteLabel], "Emote and Menu show icons alike")
		if !p.plain {
			for _, label := range []string{interactLabel, emoteLabel, "Bag", menuLabel} {
				assert.True(t, shown[label], "%s shows its icon", label)
			}
			if !l.compact {
				assert.True(t, shown[monstersLabel], "Monsters shows its icon")
			}
		}
	})
}

func TestDPadIsOneCross(t *testing.T) {
	eachOverworld(t, func(t *testing.T, l layout, f fontSet) {
		if l.compact {
			return
		}
		p := overworldControls(l, f)
		down, left, right, up := p.arrows[0], p.arrows[1], p.arrows[2], p.arrows[3]
		assert.Equal(t, p.hub.Size(), up.Size(), "the arms are as big as the center")
		assert.Equal(t, image.Pt(p.hub.Min.X, p.hub.Min.Y), image.Pt(up.Min.X, up.Max.Y), "up adjoins the center")
		assert.Equal(t, image.Pt(p.hub.Min.X, p.hub.Max.Y), down.Min, "down adjoins the center")
		assert.Equal(t, image.Pt(p.hub.Min.X, p.hub.Min.Y), image.Pt(left.Max.X, left.Min.Y), "left adjoins the center")
		assert.Equal(t, image.Pt(p.hub.Max.X, p.hub.Min.Y), right.Min, "right adjoins the center")
		pad := image.Rect(left.Min.X, up.Min.Y, right.Max.X, down.Max.Y).Inset(-4)
		for _, b := range []image.Rectangle{p.interact, p.emote, p.party, p.bag, p.menu, p.toggle} {
			assert.False(t, b.Overlaps(pad), "buttons stay clear of the pad")
		}
		for dir, r := range p.targets {
			assert.True(t, p.arrows[dir].In(r), "arrow %d's target %v holds its arm", dir, r)
			assert.True(t, r.In(l.bounds), "arrow %d's target %v is on screen", dir, r)
			assert.False(t, r.Overlaps(p.hub), "arrow %d's target leaves the center alone", dir)
			for other, o := range p.targets {
				assert.True(t, dir == other || !r.Overlaps(o), "arrow %d's target overlaps %d's", dir, other)
			}
			for _, b := range []image.Rectangle{p.interact, p.emote, p.party, p.bag, p.menu, p.toggle} {
				assert.False(t, r.Overlaps(b), "arrow %d's target %v overlaps a button %v", dir, r, b)
			}
		}
		if l.wide {
			assert.Equal(t, p.arrows, p.targets, "landscape's targets are its arms")
		}
	})
}

// TestPortraitDPadIsThumbSized checks that the portrait D-pad's arms are big enough to find
// and hold with a thumb on a phone, without taking any of the world's view.
func TestPortraitDPadIsThumbSized(t *testing.T) {
	f := testFonts()
	for _, v := range append([]image.Point{{360, 780}, {430, 932}}, viewports...) {
		w, h := uiSize(v.X, v.Y)
		if w > h || v.X < 360 {
			continue
		}
		l := screenLayout(w, h, f, false)
		css := float64(v.X) / float64(w)
		p := overworldControls(l, f)
		for dir, r := range p.arrows {
			assert.GreaterOrEqual(t, r.Dx(), padArm, "%v: arm %d", v, dir)
			assert.GreaterOrEqual(t, float64(min(r.Dx(), r.Dy()))*css, 44.0, "%v: arm %d is at least 44 CSS px", v, dir)
			assert.GreaterOrEqual(t, float64(min(p.targets[dir].Dx(), p.targets[dir].Dy()))*css, 44.0, "%v: target %d", v, dir)
		}
		assert.Equal(t, image.Rect(0, headerHeight, w, h-2-padPanel), l.view, "%v: the view still reaches the panel", v)
	}
}

func TestPortraitShowsMoreOfTheWorld(t *testing.T) {
	f := testFonts()
	for _, v := range viewports {
		w, h := uiSize(v.X, v.Y)
		if w > h {
			continue
		}
		l := screenLayout(w, h, f, false)
		// The old layout framed a 228-wide view from y=28 down to the dialogue's bottom, h-116.
		old := box(6, 28, 228, h-144)
		assert.GreaterOrEqual(t, l.view.Dy(), old.Dy()+20, "%dx%d: the controls are shorter", v.X, v.Y)
		assert.Greater(t, l.view.Dx(), old.Dx(), "%dx%d: the view runs edge to edge", v.X, v.Y)
	}
}

func TestCompactLayoutShowsMoreOfTheMap(t *testing.T) {
	f := testFonts()
	for _, v := range viewports {
		w, h := uiSize(v.X, v.Y)
		pad, bar := screenLayout(w, h, f, false), screenLayout(w, h, f, true)
		name := fmt.Sprintf("%dx%d", v.X, v.Y)
		if pad.wide {
			assert.Equal(t, controlWidth(f)-compactWidth(f), bar.scene.Dx()-pad.scene.Dx(), "%s: the room the toolbar frees goes to the map", name)
		}
		// The freed column (or panel) is a smaller share of wider (or taller) screens' maps.
		if pad.wide && 9*pad.bounds.Dx() <= 16*pad.bounds.Dy() || !pad.wide && pad.bounds.Dy() <= 600 {
			assert.Greater(t, bar.scene.Dx()*bar.scene.Dy(), pad.scene.Dx()*pad.scene.Dy()*6/5, "%s: hiding the D-pad shows at least a fifth more map", name)
		}
		assert.GreaterOrEqual(t, bar.scene.Dx(), pad.scene.Dx(), name)
		assert.GreaterOrEqual(t, bar.scene.Dy(), pad.scene.Dy(), name)
		assert.Equal(t, pad.scene.Min, bar.scene.Min, name)
		assert.Equal(t, pad.menu, bar.menu, "%s: menus don't move", name)
		assert.Equal(t, pad.bounds, bar.bounds, name)
		assert.Equal(t, headerGeometry(pad, f.small, 1), headerGeometry(bar, f.small, 1), name)
		// The dialogue gives way to the map: shorter in portrait, narrower in landscape.
		if pad.wide {
			assert.Less(t, bar.dialogue.Dx(), pad.dialogue.Dx(), name)
		} else {
			assert.Less(t, bar.dialogue.Dy(), pad.dialogue.Dy(), name)
		}
		assert.Less(t, bar.controls.Dx()*bar.controls.Dy(), pad.controls.Dx()*pad.controls.Dy(), name)
	}
}

func TestDialogueFitsPlacesAndSpeakers(t *testing.T) {
	eachOverworld(t, func(t *testing.T, l layout, f fontSet) {
		box := l.dialogue.Inset(6)
		for _, m := range game.World {
			titles := []string{m.Name}
			for _, npc := range m.NPCs {
				titles = append(titles, npc.Name)
			}
			for _, title := range titles {
				lines := dialogueTitle(l, title, f)
				assert.LessOrEqual(t, len(lines), 2, "%q", title)
				if l.compact {
					assert.Equal(t, title, strings.Join(lines, " "), "compact titles are never shortened")
				}
				for _, line := range lines {
					assert.LessOrEqual(t, f.title.width(line), box.Dx()-30, "%q runs into the page button", line)
				}
				text := dialogueText(l, len(lines), f)
				assert.True(t, text.In(l.dialogue), "%q leaves the dialogue box", title)
				assert.GreaterOrEqual(t, f.body.lines(text.Dy()), 2, "%q leaves room for two lines of speech", title)
				assert.GreaterOrEqual(t, text.Dy(), 2*f.body.line())
			}
			lines := dialogueTitle(l, m.Name, f)
			text := dialogueText(l, len(lines), f)
			// The place's description is shown whole, without paging.
			assert.LessOrEqual(t, len(f.body.wrap(m.Subtitle+".", text.Dx()))*f.body.line(), text.Dy(), m.Subtitle)
		}
	})
}
func TestBattleControlsFitTheLongestContent(t *testing.T) {
	eachLayout(t, func(t *testing.T, l layout, f fontSet) {
		for _, kind := range []struct {
			name       string
			duel, wild bool
		}{{"wild", false, true}, {"trainer", false, false}, {"duel", true, false}} {
			labels := battleTabLabels(kind.duel, kind.wild)
			b := battleControls(l.controls, 2, 2, labels, f)
			require.True(t, b.inner.In(l.controls.Inset(2)))
			rects := map[string]image.Rectangle{}
			for i, r := range b.cells {
				rects[fmt.Sprintf("cell %d", i)] = r
				target(t, "cell", r)
			}
			for i, r := range b.tabs {
				rects[labels[i]] = r
				target(t, labels[i], r)
				fits(t, f, r, labels[i])
			}
			separate(t, b.inner, rects)
			moves := battleControls(l.controls, 2, 2, labels, f).cells[0]
			for _, mv := range game.Moves {
				name, detail := moveText(moves)
				assert.LessOrEqual(t, f.small.width(mv.Name), labelRoom(moves), mv.Name)
				assert.LessOrEqual(t, f.small.width(moveDetail(mv, mv.PP)), labelRoom(moves), moveDetail(mv, mv.PP))
				assert.True(t, name.In(moves) && detail.In(moves), "%s text leaves its button", mv.Name)
				assert.LessOrEqual(t, detail.Max.Y, moves.Max.Y-5, "%s text runs into the PP bar", mv.Name)
			}
			// The Bag shows its items, then Item info, in cells no smaller than the minimum.
			bag := bagCells(l.controls, labels, kind.wild, f)
			items := bagItems(kind.wild)
			require.Len(t, bag, len(items)+1, "%s: a cell for every item and Item info", kind.name)
			cells := map[string]image.Rectangle{}
			for i, j := range items {
				cells[game.Items[j].Name] = bag[i]
				target(t, game.Items[j].Name, bag[i])
				cellFits(t, f, bag[i], game.Items[j].Name, "×99")
			}
			info := bag[len(items)]
			cells[itemInfoLabel] = info
			target(t, itemInfoLabel, info)
			fits(t, f, info, itemInfoLabel)
			separate(t, b.inner, cells)
			for _, tab := range b.tabs {
				for name, r := range cells {
					assert.False(t, r.Overlaps(tab), "%s %v overlaps a tab", name, r)
				}
			}
		}
	})
}

func TestBattleBagHoldsEveryItem(t *testing.T) {
	assert.Equal(t, []int{0, 1, 2, 3, 4}, bagItems(true), "wild battles offer snares, tonics and the Cordial")
	assert.Equal(t, []int{2, 3, 4}, bagItems(false), "trainer battles offer only tonics and the Cordial")
	f := testFonts()
	for _, v := range []image.Point{{390, 844}, {320, 568}, {844, 390}, {1280, 800}} {
		w, h := uiSize(v.X, v.Y)
		l := screenLayout(w, h, f, false)
		labels := battleTabLabels(false, false)
		grid := battleControls(l.controls, 2, 2, labels, f).cells
		trainer := bagCells(l.controls, labels, false, f)
		assert.Equal(t, grid, trainer, "%v: trainer battles keep the moves' grid, Item info last", v)
	}
}

// partyButtonsFit checks Party's action buttons in r: every label whole, inside r, apart
// and big enough to tap.
func partyButtonsFit(t *testing.T, f fontSet, r image.Rectangle) {
	t.Helper()
	buttons := partyActionButtons(r, f)
	require.Len(t, buttons, len(partyActions))
	named := map[string]image.Rectangle{}
	for i, b := range buttons {
		named[partyActions[i]] = b
		target(t, partyActions[i], b)
		assert.GreaterOrEqual(t, b.Dy(), tabHeight, "%q is at least as tall as a tab", partyActions[i])
		assert.GreaterOrEqual(t, b.Dx(), f.title.width(partyActions[i])+2*buttonPad, "%q is never cut", partyActions[i])
	}
	separate(t, r, named)
}

func cellFits(t *testing.T, f fontSet, r image.Rectangle, name, detail string) {
	t.Helper()
	nameAt, detailAt, ok := cellText(r, name, detail, f)
	assert.True(t, ok, "%q and %q don't fit %v", name, detail, r)
	assert.True(t, nameAt.In(r) && detailAt.In(r.Inset(1)), "%q and %q leave %v", name, detail, r)
	assert.False(t, nameAt.Overlaps(detailAt) && nameAt.Max.Y > detailAt.Min.Y+f.small.ascent-f.small.cap,
		"%q overlaps %q", name, detail)
}

func TestTransitionLayoutFits(t *testing.T) {
	// A duel names the opponent, whose name may be one word too long for a line.
	long := "99s · Duel · " + strings.Repeat("W", game.MaxNicknameRunes)
	titles := []string{long, "Coastal League", "Wild Pogo"}
	for _, m := range game.World {
		for _, npc := range m.NPCs {
			titles = append(titles, npc.Name)
		}
	}
	eachOverworld(t, func(t *testing.T, l layout, f fontSet) {
		for _, title := range titles {
			g := transitionGeometry(l, title, f)
			assert.Equal(t, l.dialogue.Union(l.controls), g.panel,
				"one panel takes the dialogue box and the controls")
			if title != long {
				assert.Equal(t, title, strings.Join(g.title, " "), "titles are never shortened")
			}
			for i, line := range g.title {
				r := box(g.text.Min.X, g.titleY+i*f.title.line(), f.title.width(line), f.title.line())
				assert.True(t, r.In(g.panel.Inset(5)), "%q leaves the panel", line)
				assert.False(t, r.Overlaps(g.cont), "%q runs into Continue", line)
			}
			assert.GreaterOrEqual(t, g.text.Min.Y, g.titleY+len(g.title)*f.title.line(), "%q overlaps its text", title)
			assert.False(t, g.text.Overlaps(g.cont), "%q: the text runs under Continue", title)
			assert.True(t, g.text.In(g.panel.Inset(4)), "%q: the text leaves the panel", title)
			assert.GreaterOrEqual(t, f.body.lines(g.text.Dy()), 3, "%q leaves room for three lines", title)
			assert.True(t, g.chevron.In(g.panel.Inset(6)))
		}
		g := transitionGeometry(l, "Wild Pogo", f)
		target(t, continueLabel, g.cont)
		fits(t, f, g.cont, continueLabel)
		assert.True(t, g.cont.In(l.dialogue.Inset(2)), "Continue %v is inside the dialogue box %v", g.cont, l.dialogue)
		if l.compact {
			assert.True(t, g.hint.Empty())
			return
		}
		lines := f.small.wrap(skipHint, g.hint.Dx())
		assert.LessOrEqual(t, len(lines), 2, lines)
		for _, line := range lines {
			assert.NotContains(t, line, ellipsis)
		}
		assert.Equal(t, len(lines)*f.small.line(), g.hint.Dy())
		assert.True(t, g.hint.In(g.panel.Inset(6)))
		assert.False(t, g.hint.Overlaps(g.text))
	})
}

// Continue disappears when a battle message reads on by itself, and the battle menu or the
// monster selection takes its place. Nothing they offer may lie under it, so a tap meant
// for Continue can't pick a move, a tab or a monster.
func TestContinueClearsBattleActions(t *testing.T) {
	eachLayout(t, func(t *testing.T, l layout, f fontSet) {
		cont := continueButton(l, f)
		for _, kind := range []struct{ duel, wild bool }{{false, true}, {false, false}, {true, false}} {
			labels := battleTabLabels(kind.duel, kind.wild)
			b := battleControls(l.controls, 2, 2, labels, f)
			s := switchGeometry(l, labels, f)
			actions := append(append([]image.Rectangle{}, b.cells...), b.tabs...)
			for _, k := range s.cards {
				actions = append(actions, k.card)
			}
			for _, r := range append(actions, s.tabs...) {
				assert.False(t, cont.Overlaps(r), "Continue %v overlaps %v", cont, r)
			}
		}
	})
	// A battle's last message gives way to the overworld, with or without the D-pad.
	eachOverworld(t, func(t *testing.T, l layout, f fontSet) {
		battle := screenLayout(l.bounds.Dx(), l.bounds.Dy(), f, false)
		p := overworldControls(l, f)
		for _, cont := range []image.Rectangle{continueButton(l, f), continueButton(battle, f)} {
			for _, r := range append(p.arrows[:], p.hub, p.interact, p.emote, p.party, p.bag, p.menu, p.toggle) {
				assert.False(t, cont.Overlaps(r), "Continue %v overlaps the overworld's %v", cont, r)
			}
		}
	})
}

func TestLandscapeColumnFitsMoves(t *testing.T) {
	f := testFonts()
	w := controlWidth(f)
	assert.Greater(t, w, 156, "the longest move details need more than the old fixed column")
	assert.Equal(t, w, screenLayout(425, 240, f, false).controls.Dx())
}

func TestPortraitLayout(t *testing.T) {
	f := testFonts()
	for _, h := range []int{340, 500, 600} {
		l := screenLayout(240, h, f, false)
		assert.Equal(t, layout{bounds: box(0, 0, 240, h), scene: box(4, 26, 232, h-205), dialogue: box(4, h-175, 232, 70),
			controls: box(2, h-102, 236, 100), menu: box(4, 26, 232, h-30), view: box(0, 22, 240, h-124)}, l)
		p := overworldControls(l, f)
		assert.Equal(t, box(37, h-97, 30, 30), p.arrows[3])
		assert.Equal(t, box(37, h-67, 30, 30), p.hub)
		assert.Equal(t, box(37, h-102, 30, 35), p.targets[3], "up's target reaches the panel's top")
		assert.Equal(t, box(0, h-67, 37, 30), p.targets[1], "left's target reaches the screen's edge")
		assert.Equal(t, box(67, h-67, 32, 30), p.targets[2])
		assert.Equal(t, box(37, h-37, 30, 37), p.targets[0], "down's target reaches the screen's bottom")
		assert.Equal(t, box(102, h-97, 131, 30), p.interact)
		// Monsters, Bag and Menu share a row below Interact, as evenly as their labels allow,
		// and Hide sits under Menu with Emote beside it.
		assert.Equal(t, box(102, h-64, 54, 31), p.party)
		assert.Equal(t, box(160, h-64, 35, 31), p.bag)
		assert.Equal(t, box(199, h-64, 34, 31), p.menu)
		assert.Equal(t, image.Rect(191, h-32, 234, h), p.toggle)
		assert.Equal(t, image.Rect(102, h-31, 188, h-4), p.emote)
		// Battle cells are two columns and tabs are quarter-width slots from the left.
		b := battleControls(l.controls, 2, 3, battleTabLabels(true, false), f)
		assert.Equal(t, box(121, h-53, 111, 19), b.cells[5])
		for i, tab := range b.tabs {
			assert.Equal(t, box(7+i*57, h-28, 55, 21), tab)
		}
	}
}

func TestRosterFitsTheMenu(t *testing.T) {
	eachLayout(t, func(t *testing.T, l layout, f fontSet) {
		r := l.menu.Inset(7)
		for _, n := range []int{0, 1, game.PartyMax, 65, game.StorageMax} {
			party := n <= game.PartyMax
			g := rosterGeometry(l, n, party, f)
			named := map[string]image.Rectangle{"party": g.tabs[0], "storage": g.tabs[1], "back": g.back,
				"summary": g.summary, "actions": g.actions, "notice": g.notice}
			for i, k := range g.cards {
				named[fmt.Sprintf("card %d", i)] = k.card
				target(t, "card", k.card)
				for part, r := range map[string]image.Rectangle{"sprite": k.sprite, "emblem": k.emblem, "name": k.name, "level": k.level, "bar": k.bar, "hp": k.hp} {
					assert.True(t, r.In(k.card), "card %d's %s %v is outside %v", i, part, r, k.card)
				}
				separate(t, k.card, map[string]image.Rectangle{"sprite": k.sprite, "emblem": k.emblem, "name": k.name, "level": k.level})
				assert.False(t, k.bar.Overlaps(k.hp), "the HP numbers sit beside the bar")
				assert.False(t, k.name.Overlaps(k.bar), "the bar sits under the name")
				assert.GreaterOrEqual(t, k.name.Dx(), rosterNameWidth(f), "every species name fits")
				assert.GreaterOrEqual(t, k.level.Dx(), f.small.width(levelText(rosterCardLevel)))
				assert.Equal(t, k.name.Dx(), k.nameRoom(levelText(rosterCardLevel), f), "two-digit levels leave every name whole")
				assert.GreaterOrEqual(t, k.nameRoom(levelText(widestLevel), f), f.title.width("Pung…"), "three-digit levels keep names recognizable")
				assert.GreaterOrEqual(t, k.bar.Dx(), hpLabelWidth+rosterBarMin, "the HP bar has room to show")
				assert.GreaterOrEqual(t, k.hp.Dx(), f.small.width(hpNumbers(maxHP(), maxHP())))
				// Higher levels' HP shortens the bar instead of covering it.
				high := hpNumbers(widestHP(), widestHP())
				bar := barBeside(k.bar, k.hp.Max.X, high, f.small)
				assert.LessOrEqual(t, bar.Max.X+4, k.hp.Max.X-f.small.width(high), "the bar clears %s", high)
				assert.GreaterOrEqual(t, bar.Dx(), hpLabelWidth+8, "a short bar still shows")
			}
			paged := !g.prev.Empty()
			assert.Equal(t, n > g.perPage(), paged, "%d monsters: page controls only when one page can't hold them", n)
			if paged {
				named["prev"], named["next"], named["position"] = g.prev, g.next, g.position
				target(t, "prev", g.prev)
				target(t, "next", g.next)
				fits(t, f, g.prev, prevLabel)
				fits(t, f, g.next, nextLabel)
				assert.GreaterOrEqual(t, g.position.Dx(), f.small.width(rosterPosition(game.StorageMax, game.StorageMax, game.StorageMax)))
				assert.Equal(t, (n+g.perPage()-1)/g.perPage(), g.pages(n))
			}
			separate(t, r, named)
			for i, label := range rosterTabLabels(game.PartyMax, game.StorageMax) {
				fits(t, f, g.tabs[i], label)
			}
			if party {
				partyButtonsFit(t, f, g.actions)
			} else {
				fits(t, f, g.actions, addLabel)
			}
			fits(t, f, g.actions, tradeOfferLabel)
			assert.GreaterOrEqual(t, g.summary.Dx(), rosterSummaryWidth(f), "the summary shows any name and its XP")
			if n <= game.PartyMax {
				assert.False(t, paged, "the whole party fits one page")
			}
		}
		// The cards fill the menu: no room is left for another row or column.
		g := rosterGeometry(l, game.StorageMax, false, f)
		last := g.cards[len(g.cards)-1].card
		assert.Less(t, r.Max.X-last.Max.X, rosterCardWidth(f)+rosterGap, "no room for another column")
		below := g.summary.Min.Y
		if g.prev.Min.Y > r.Min.Y {
			below = g.prev.Min.Y
		}
		assert.Less(t, below-4-last.Max.Y, g.cardHeight+rosterGap, "no room for another row")
		assert.GreaterOrEqual(t, g.cardHeight, rosterCardMin)
	})
}

func TestTonicPickerFitsTheMenu(t *testing.T) {
	eachLayout(t, func(t *testing.T, l layout, f fontSet) {
		for _, j := range bagItems(false) {
			item := game.Items[j]
			g := tonicGeometry(l, item, f)
			require.Len(t, g.cards, game.PartyMax, "the whole party shows on one page")
			named := map[string]image.Rectangle{"heading": g.heading, "back": g.back, "icon": g.icon, "count": g.count, "desc": g.desc, "notice": g.notice}
			for i, k := range g.cards {
				named[fmt.Sprintf("card %d", i)] = k.card
				target(t, "card", k.card)
			}
			separate(t, l.menu.Inset(7), named)
			assert.GreaterOrEqual(t, g.heading.Dx(), f.title.width(tonicHeading(item)), item.Name)
			assert.GreaterOrEqual(t, g.count.Dx(), f.body.width(tonicCount(item, game.ItemStackMax)), item.Name)
			assert.GreaterOrEqual(t, g.count.Dy(), f.body.line())
			assert.LessOrEqual(t, len(f.small.wrap(item.Description(), g.desc.Dx()))*f.small.line(), g.desc.Dy(), "the %s's description is cut", item.Name)
		}
	})
}

func TestItemPickerOffersOnlyMonstersTheItemHelps(t *testing.T) {
	party := []game.Monster{{ID: 1, Species: 57, Level: 30, HP: 20}, {ID: 2, Species: 51, Level: 24, HP: 0},
		{ID: 3, Species: 51, Level: 31}, {ID: 4, Species: 57, Level: 12, HP: 1}}
	party[2].Heal()
	for _, j := range []int{2, 3} {
		assert.Equal(t, []bool{true, false, false, true}, itemTargets(game.Items[j], party), "%s: the active monster and the bench alike; not fainted or full", game.Items[j].Name)
	}
	assert.Equal(t, []bool{false, true, false, false}, itemTargets(game.Items[4], party), "a Cordial: only the fainted")
	assert.Equal(t, []bool{false, false, false, false}, itemTargets(game.Items[0], party), "a Snare isn't used on the Party")
	assert.Equal(t, "items", battleBack("tonic"), "leaving the picker returns to the Bag without an intent")
	assert.Equal(t, "items", battleBack("item-info"))
	assert.Equal(t, "moves", battleBack("items"))
	assert.Equal(t, "moves", battleBack("switch"))
}

// The cards per page at the sizes playtesters use: a whole party everywhere and, on landscape
// screens and desktops, more than twice the four the old two-row grid showed.
func TestRosterEntriesPerViewport(t *testing.T) {
	f := testFonts()
	for _, c := range []struct {
		w, h          int
		columns, rows int
	}{
		{390, 844, 1, 11}, {844, 390, 3, 4}, {1280, 800, 3, 4}, {1920, 1080, 3, 4}, {768, 1024, 1, 5}, {2560, 1080, 4, 4},
	} {
		w, h := uiSize(c.w, c.h)
		g := rosterGeometry(screenLayout(w, h, f, false), 65, false, f)
		assert.Equal(t, [2]int{c.columns, c.rows}, [2]int{g.columns, g.rows}, "%dx%d with 65 stored", c.w, c.h)
		party := rosterGeometry(screenLayout(w, h, f, false), game.PartyMax, true, f)
		assert.True(t, party.prev.Empty(), "%dx%d shows the whole party without paging", c.w, c.h)
	}
}

func TestAccountMenuDoesNotOverlap(t *testing.T) {
	eachLayout(t, func(t *testing.T, l layout, f fontSet) {
		r := l.menu.Inset(7)
		notice := 2 * f.body.line()
		if l.wide {
			notice = f.body.line()
		}
		a := accountLayout(r, r.Min.Y+29, notice, l.wide, f)
		separate(t, image.Rect(r.Min.X, r.Min.Y+29, r.Max.X, r.Max.Y-notice), map[string]image.Rectangle{
			"fields": a.fields, "diagnostics": a.diagnostics, "text": a.text, "credits": a.credits, "logout": a.logout,
		})
		fits(t, f, a.diagnostics, "Diagnostics: off")
		fits(t, f, a.credits, "Artwork credits")
		fits(t, f, a.logout, "Logging out…")
		for _, text := range []string{accountText, guestAccountText} {
			assert.LessOrEqual(t, len(f.body.wrap(text, a.text.Dx()))*f.body.line(), a.text.Dy(), "the account text is cut: %s", text)
		}
	})
}

func TestMenuButtonRowsFitTheirLabels(t *testing.T) {
	eachLayout(t, func(t *testing.T, l layout, f fontSet) {
		r := l.menu.Inset(7)
		help := guideHelp(r, f)
		fits(t, f, help, helpLabel)
		target(t, helpLabel, help)
		separate(t, r, map[string]image.Rectangle{"title": box(r.Min.X, r.Min.Y, f.title.width("Guide"), 23), helpLabel: help, "Back": backButton(r)})

		list := r
		if l.wide {
			half := (r.Dx() - 10) / 2
			list = box(r.Max.X-half, r.Min.Y+27, half, r.Max.Y-r.Min.Y-27)
		}
		rects := map[string]image.Rectangle{"Rivals": box(list.Min.X, list.Min.Y, f.title.width("Rivals"), 20)}
		for i, tab := range rivalTabs(list, f) {
			fits(t, f, tab, rivalOrders[i])
			rects[rivalOrders[i]] = tab
		}
		separate(t, list, rects)
	})
}

func TestMainMenuAndSettingsFit(t *testing.T) {
	eachLayout(t, func(t *testing.T, l layout, f fontSet) {
		r := l.menu.Inset(7)
		y := r.Min.Y + 29
		g := mainMenuLayout(r, y, l.wide, f)
		require.Len(t, g.buttons, len(mainMenuLabels))
		rects := map[string]image.Rectangle{"progress": image.Rect(g.panel.Min.X, g.tab.Min.Y, g.panel.Max.X, g.panel.Max.Y)}
		for i, b := range g.buttons {
			label := mainMenuLabels[i]
			target(t, label, b)
			assert.GreaterOrEqual(t, b.Dy(), menuButtonMin, "%s is a main destination", label)
			face := image.Rect(b.Min.X+1, b.Min.Y+1, b.Max.X-1, b.Max.Y-2)
			m := menuButtonFace(b, mainMenuIcons[i], label, f)
			assert.LessOrEqual(t, len(m.lines), 2, "%s wraps onto at most two lines", label)
			for _, line := range m.lines {
				assert.LessOrEqual(t, f.title.width(line), m.text.Dx(), "%s: %q", label, line)
			}
			assert.True(t, m.icon.In(face), "%s icon %v is on the face %v", label, m.icon, face)
			assert.True(t, m.text.In(face), "%s label %v is on the face %v", label, m.text, face)
			assert.False(t, m.icon.Overlaps(m.text), "%s icon and label", label)
			rects[label] = b
		}
		separate(t, image.Rect(r.Min.X, y, r.Max.X, r.Max.Y), rects)
		// Monsters caught | Duels, Moves | Guide, then Settings across both columns.
		b := g.buttons
		for _, pair := range [][2]int{{0, 1}, {2, 3}} {
			assert.Equal(t, b[pair[0]].Min.Y, b[pair[1]].Min.Y, "%s beside %s", mainMenuLabels[pair[0]], mainMenuLabels[pair[1]])
			assert.Less(t, b[pair[0]].Max.X, b[pair[1]].Min.X)
		}
		assert.Less(t, b[1].Max.Y, b[2].Min.Y)
		assert.Less(t, b[3].Max.Y, b[4].Min.Y)
		assert.Equal(t, image.Rect(b[2].Min.X, b[4].Min.Y, b[3].Max.X, b[4].Max.Y), b[4], "Settings spans both columns")
		if l.wide {
			assert.Less(t, b[1].Max.X, g.panel.Min.X, "Progress is right of the buttons")
		} else {
			assert.Less(t, b[4].Max.Y, g.tab.Min.Y, "Progress is below the buttons")
			assert.Equal(t, r.Max.Y, g.panel.Max.Y, "Progress reaches the bottom, leaving no blank area")
		}
		// The gold tab is centered on the panel's top edge.
		assert.Equal(t, g.panel.Min.Y, (g.tab.Min.Y+g.tab.Max.Y)/2, "the tab straddles the top edge")
		assert.InDelta(t, (g.panel.Min.X+g.panel.Max.X)/2, (g.tab.Min.X+g.tab.Max.X)/2, 1, "the tab is centered")
		assert.LessOrEqual(t, f.title.width(progressTitle)+8, g.tab.Dx())

		inner := image.Rect(g.panel.Min.X+2, g.tab.Max.Y, g.panel.Max.X-2, g.panel.Max.Y-2)
		assert.LessOrEqual(t, 2*f.title.width("100%")+f.title.width(" complete"), g.heading.Dx(), "the heading fits")
		rects = map[string]image.Rectangle{"heading": g.heading}
		for i, row := range g.rows {
			label := progressLabels[i]
			// The widest counts each row can show.
			count := []string{"92/92", "7/7", "19/19", "5/5"}[i]
			assert.LessOrEqual(t, f.title.width(label)+6+f.title.width(count), row.text.Dx(), "%s %s fits", label, count)
			assert.LessOrEqual(t, iconSize(progressIcons[i]).X, row.icon.Dx())
			assert.LessOrEqual(t, iconSize(progressIcons[i]).Y, row.icon.Dy())
			assert.GreaterOrEqual(t, row.bar.Dx(), 100, "%s bar is long enough to read", label)
			assert.Less(t, row.text.Max.Y, row.bar.Max.Y)
			rects[label+" icon"], rects[label+" text"], rects[label+" bar"] = row.icon, row.text, row.bar
			if i > 0 {
				assert.Less(t, g.rows[i-1].bar.Max.Y, row.text.Min.Y, "rows are in order")
			}
		}
		separate(t, inner, rects)
		assert.Less(t, g.heading.Max.Y, g.rows[0].text.Min.Y, "the percentage heads the rows")
		// The rows spread over the panel rather than leaving a blank area below them.
		assert.LessOrEqual(t, g.panel.Max.Y-g.rows[3].bar.Max.Y, g.rows[0].text.Min.Y-g.heading.Max.Y+4,
			"no more room below the rows than between the heading and them")

		rects = map[string]image.Rectangle{}
		for i, row := range settingsLayout(r, y, l.wide) {
			target(t, settingsLabels[i], row)
			// The longest values each row can show beside or below its name.
			detail := []string{"Off", "2x", "Standard", "Hidden", "Look, nickname", "Record, collection", "Discord, credits"}[i]
			_, _, ok := cellText(row, settingsLabels[i], detail, f)
			assert.True(t, ok, "%s: %s fits %v", settingsLabels[i], detail, row)
			rects[settingsLabels[i]] = row
		}
		separate(t, image.Rect(r.Min.X, y, r.Max.X, r.Max.Y), rects)

		keyboard, touch, badgesTitle, badges := guideLayout(r, y, f)
		rects = map[string]image.Rectangle{"keyboard": keyboard, "touch": touch,
			"badges": box(r.Min.X, badgesTitle, f.title.width("Badges 7/7"), f.title.line())}
		for i, b := range badges {
			assert.LessOrEqual(t, 9+f.small.width(game.BadgeNames[i]), b.Dx(), "%s badge name is cut", game.BadgeNames[i])
			rects[game.BadgeNames[i]] = b
		}
		separate(t, image.Rect(r.Min.X, y, r.Max.X, r.Max.Y), rects)
	})
}

func TestRiderMenusFitAboveTheNotice(t *testing.T) {
	eachLayout(t, func(t *testing.T, l layout, f fontSet) {
		r := l.menu.Inset(7)
		notice := 2 * f.body.line()
		if l.wide {
			notice = f.body.line()
		}
		bottom := r.Max.Y - notice
		// A nearby rider's five buttons, and a profile's rivalry card and its button.
		_, side := riderColumns(r, r.Min.Y+29, riderHeader, l.wide)
		actions := riderActions(side)
		for details, height := range map[int]int{riderHeader: actions[4].Max.Y - side.Min.Y, profileHeader + profileStats: 118} {
			info, side := riderColumns(r, r.Min.Y+29, details, l.wide)
			controls := box(side.Min.X, side.Min.Y, side.Dx(), height)
			assert.LessOrEqual(t, controls.Max.Y, bottom, "controls run into the notice")
			assert.False(t, controls.Overlaps(box(info.Min.X, info.Min.Y, info.Dx(), details)))
			fits(t, f, controls, "Rivalry history")
		}
		buttons := map[string]image.Rectangle{}
		for i, label := range riderActionLabels {
			buttons[label] = actions[i]
			target(t, label, actions[i])
			fits(t, f, actions[i], label)
		}
		separate(t, side, buttons)
	})
}

func TestMapLegendFitsTheChart(t *testing.T) {
	eachLayout(t, func(t *testing.T, l layout, f fontSet) {
		chart := atlasChart(l)
		for _, local := range []bool{false, true} {
			icons, swatches := legendGeometry(chart, local, f)
			require.Len(t, icons, game.MarkRider+1, "every map icon has a key")
			assert.Equal(t, "Other rider", icons[game.MarkRider].text)
			entries := map[string]image.Rectangle{}
			for _, e := range append(icons, swatches...) {
				entries[e.text+" mark"], entries[e.text] = image.Rectangle{e.mark, e.mark}.Inset(-5), e.label
			}
			separate(t, chart.Inset(2), entries)
		}
	})
}

func TestTravelControlsFitInBothLayouts(t *testing.T) {
	eachLayout(t, func(t *testing.T, l layout, f fontSet) {
		r := l.menu.Inset(6)
		chart := atlasChart(l)
		info, travel := atlasInfoGeometry(r, chart, l.wide, true)
		separate(t, r, map[string]image.Rectangle{"chart": chart, "info": info, "Fast Travel": travel})
		target(t, "Fast Travel", travel)
		fits(t, f, travel, "Fast Travel")
		if !l.wide {
			tools := map[string]image.Rectangle{"Fast Travel": travel}
			for i, label := range []string{"Center", "-", "+", "Key"} {
				tools[label] = atlasTools(r, info, false, true)[i]
				fits(t, f, tools[label], label)
			}
			separate(t, r, tools)
		}
		r = l.menu.Inset(7)
		row, rider := onlineRiderGeometry(r, r.Min.Y+60, 0, l.wide)
		separate(t, r, map[string]image.Rectangle{"rider details": row, "Fast Travel to Player": rider})
		target(t, "Fast Travel to Player", rider)
		fits(t, f, rider, "Fast Travel to Player")
		_, side := riderColumns(r, r.Min.Y+29, profileHeader+profileStats, l.wide)
		fits(t, f, profileTravel(side), "Fast Travel to Player")
	})
}

func TestBattleCardsFitEmblemNameAndLevel(t *testing.T) {
	eachLayout(t, func(t *testing.T, l layout, f fontSet) {
		cards := battleCards(l.scene.Size())
		for side, card := range cards {
			level := levelText(99) // Longer levels may shorten a long name; see below.
			for _, s := range game.Dex {
				emblem, nameX, name, levelX := cardHeader(card, s.Name, level, f)
				require.Equal(t, s.Name, name, "%s fits beside its emblem", s.Name)
				baseline := card.Min.Y + 16
				text := map[string]image.Rectangle{
					"name":  image.Rect(nameX, baseline-f.title.cap, nameX+f.title.width(name), baseline),
					"level": image.Rect(levelX, baseline-f.small.cap, card.Max.X-6, baseline),
					"HP":    image.Rect(card.Min.X+6, card.Min.Y+20+hpBarHeight-f.small.cap, card.Max.X-6, card.Min.Y+20+hpBarHeight),
				}
				separate(t, card.Inset(1), map[string]image.Rectangle{"emblem": emblem, "name": text["name"], "level": text["level"]})
				// The caught check overlaps only the emblem's corner and stays clear of the
				// name and HP bar, so the card keeps its size and the type stays readable.
				text["caught check"] = caughtBadge(emblem)
				separate(t, card.Inset(2), text)
				overlap := emblem.Intersect(text["caught check"])
				assert.False(t, overlap.Empty())
				assert.LessOrEqual(t, 2*overlap.Dx(), emblem.Dx())
				assert.LessOrEqual(t, 2*overlap.Dy(), emblem.Dy())
			}
			// Gym rematch foes climb without a cap: a 5-digit level is still shown in full,
			// and only then may a long name be shortened (the battle log names it).
			high := fmt.Sprintf("Lv%d", 99_999)
			for _, s := range game.Dex {
				emblem, nameX, name, levelX := cardHeader(card, s.Name, high, f)
				assert.GreaterOrEqual(t, len([]rune(name)), min(4, len([]rune(s.Name))), "%s stays recognizable", s.Name)
				baseline := card.Min.Y + 16
				separate(t, card.Inset(1), map[string]image.Rectangle{"emblem": emblem,
					"name":  image.Rect(nameX, baseline-f.title.cap, nameX+f.title.width(name), baseline),
					"level": image.Rect(levelX, baseline-f.small.cap, levelX+f.small.width(high), baseline)})
			}
			hit := battleEmblem(l.scene, side, f)
			assert.True(t, hit.In(l.scene), "side %d emblem %v in scene %v", side, hit, l.scene)
		}
		assert.False(t, battleEmblem(l.scene, 0, f).Overlaps(battleEmblem(l.scene, 1, f)))
	})
}

func TestChallengePromptsFitWithTouchSizedButtons(t *testing.T) {
	now := time.Unix(0, 0)
	var prompts []line
	for m, trainers := range game.Trainers {
		for n, tr := range trainers {
			o := game.BattleOffer{Map: m, NPC: n, Name: game.World[m].NPCs[n].Name, Role: game.TrainerRole(m, n),
				Greeting: tr.Greeting, Monsters: len(tr.Team), MinLevel: tr.Level, MaxLevel: tr.Level + len(tr.Team) - 1}
			prompts = append(prompts, challengeLine(o, m, now, false))
			if r, ok := game.GymRematches[m]; ok && tr.Badge > 0 {
				o.Greeting, o.Rematch = r.Greeting, true
				prompts = append(prompts, challengeLine(o, m, now, false))
			}
			o.Reason = "Rematches unlock after completing the gym campaign. Gym record: 12W–10L (54.5%), streak 3, best 4. Recent: W L W W L"
			prompts = append(prompts, challengeLine(o, m, now, false))
		}
	}
	require.NotEmpty(t, prompts)
	eachOverworld(t, func(t *testing.T, l layout, f fontSet) {
		for _, p := range prompts {
			g := promptGeometry(l, p, f)
			assert.True(t, g.panel.In(l.bounds), "%s's prompt %v leaves the screen", p.speaker, g.panel)
			assert.GreaterOrEqual(t, g.panel.Min.Y, l.scene.Min.Y, "%s's prompt covers the header", p.speaker)
			assert.Equal(t, p.speaker, g.name)
			bottom := g.textY + len(g.text)*f.body.line()
			if p.facts != "" {
				bottom = g.facY + len(g.facts)*f.body.line()
				for _, s := range g.facts {
					assert.LessOrEqual(t, f.body.width(s), g.panel.Dx()-16, s)
				}
			}
			rects := map[string]image.Rectangle{"text": image.Rect(g.panel.Min.X+8, g.nameY, g.panel.Max.X-8, bottom)}
			for i, b := range g.buttons {
				assert.GreaterOrEqual(t, b.Dy(), 28, "touch targets are about 44 CSS pixels")
				assert.LessOrEqual(t, f.body.width(p.responses[i].label), labelRoom(b))
				rects[p.responses[i].label] = b
			}
			separate(t, g.panel.Inset(2), rects)
		}
	})
}

func TestSwitchCardsFitEveryMonster(t *testing.T) {
	f := testFonts()
	for _, v := range viewports {
		w, h := uiSize(v.X, v.Y)
		l := screenLayout(w, h, f, false)
		// The canvas scales UI pixels to fit the viewport.
		css := min(float64(v.X)/float64(w), float64(v.Y)/float64(h))
		t.Run(fmt.Sprintf("%dx%d", v.X, v.Y), func(t *testing.T) { switchCardsFit(t, l, f, css) })
	}
}

func switchCardsFit(t *testing.T, l layout, f fontSet, css float64) {
	for _, kind := range []struct{ duel, wild bool }{{false, true}, {false, false}, {true, false}} {
		labels := battleTabLabels(kind.duel, kind.wild)
		g := switchGeometry(l, labels, f)
		require.True(t, g.panel.In(l.bounds))
		assert.False(t, g.panel.Overlaps(l.scene), "the selection %v covers the battle %v", g.panel, l.scene)
		// The tabs stay where the moves screen has them.
		assert.Equal(t, battleControls(l.controls, 2, 2, labels, f).tabs, g.tabs)
		rects := map[string]image.Rectangle{"heading": g.heading}
		for i, r := range g.tabs {
			rects[labels[i]] = r
		}
		for i, k := range g.cards {
			rects[fmt.Sprintf("card %d", i+1)] = k.card
			assert.GreaterOrEqual(t, k.card.Dy(), 28, "touch targets are about 44 CSS pixels")
			assert.GreaterOrEqual(t, float64(k.card.Dy())*css, 44.0, "card %d is %d CSS pixels tall", i+1, k.card.Dy())
		}
		separate(t, g.panel.Inset(2), rects)
		for _, heading := range []string{"Choose a monster", "99s · Choose a replacement"} {
			assert.LessOrEqual(t, f.title.width(heading), g.heading.Dx(), heading)
		}
		level := levelText(widestLevel)
		for i, k := range g.cards {
			for _, d := range game.Dex {
				require.LessOrEqual(t, f.title.width(d.Name), k.name.Dx(), "%s fits beside its emblem", d.Name)
				for _, hp := range []string{hpNumbers(maxHP(), maxHP()), faintedLabel,
					switchHP(widestHP(), widestHP(), level, k.detail.Dx(), f.small)} {
					require.LessOrEqual(t, f.small.width(level)+6+f.small.width(hp), k.detail.Dx(), "%s and %s", level, hp)
				}
			}
			for _, pressed := range []bool{false, true} {
				inside := k.card.Inset(2)
				if pressed {
					k, inside = cardLines(k.card.Add(image.Pt(0, 1)), f), k.card.Inset(1)
				}
				nameBase := k.name.Min.Y + f.title.ascent
				detailBase := k.detail.Min.Y + f.small.ascent
				separate(t, inside, map[string]image.Rectangle{
					"emblem": k.emblem,
					"name":   image.Rect(k.name.Min.X, nameBase-f.title.cap, k.name.Max.X, nameBase+f.title.descent),
					"bar":    k.bar,
					// The bar's HP label sits on its baseline, at its left.
					"level": image.Rect(k.detail.Min.X, detailBase-f.small.cap, k.detail.Min.X+f.small.width(level), detailBase+f.small.descent),
					"hp":    image.Rect(k.detail.Max.X-f.small.width(faintedLabel), detailBase-f.small.cap, k.detail.Max.X, detailBase+f.small.descent),
				})
				assert.LessOrEqual(t, k.bar.Max.Y-f.small.cap, k.bar.Min.Y, "card %d's HP label fits beside its bar", i+1)
				assert.Greater(t, k.bar.Dx()-hpLabelWidth, 40, "card %d's bar is readable", i+1)
			}
		}
	}
}

func TestSwitchableSkipsTheFaintedAndTheActive(t *testing.T) {
	party := []game.Monster{{ID: 1, Species: 57, Level: 30, HP: 20}, {ID: 2, Species: 51, Level: 24, HP: 0},
		{ID: 3, Species: 51, Level: 31, HP: 1}, {ID: 4, Species: 57, Level: 12, HP: 0}}
	p := &game.Player{Party: party, Battle: &game.Battle{Active: 0}}
	var enabled []bool
	for i := range party {
		enabled = append(enabled, switchable(p, i))
	}
	assert.Equal(t, []bool{false, false, true, false}, enabled)
	// A fainted active monster must be replaced; only the conscious bench can be chosen.
	p.Party[0].HP = 0
	p.Battle.Active = 0
	assert.False(t, switchable(p, 0))
	assert.True(t, switchable(p, 2))
}

// dprs are device pixel ratios of desktops, laptops and phones.
var dprs = []float64{1, 1.25, 1.5, 2, 2.625, 3}

// TestCameraShowsMoreOfTheWorld checks that the overworld view, at every viewport and device
// pixel ratio, shows more tiles each way than the old camera, which drew 16 UI pixel tiles in
// the scene, at a scale that maps each artwork pixel to whole device pixels, and that the
// view stays inside the UI clear of the header and the controls.
func TestCameraShowsMoreOfTheWorld(t *testing.T) {
	eachOverworld(t, func(t *testing.T, l layout, f fontSet) {
		assert.True(t, l.scene.In(l.view), "the view %v holds the scene %v", l.view, l.scene)
		assert.True(t, l.view.In(l.bounds))
		assert.False(t, l.view.Overlaps(l.controls), "%v overlaps the controls %v", l.view, l.controls)
		assert.Equal(t, headerHeight, l.view.Min.Y, "the view starts below the top bar")
		if l.wide {
			assert.LessOrEqual(t, l.view.Max.X, l.dialogue.Min.X, "the dialogue column stays beside the view")
			assert.Equal(t, image.Pt(0, l.bounds.Max.Y), image.Pt(l.view.Min.X, l.view.Max.Y), "the view runs to the screen's edges")
		} else {
			assert.Equal(t, l.controls.Min.Y, l.view.Max.Y, "the view reaches the controls")
			assert.True(t, l.dialogue.In(l.view), "the dialogue box covers the view's bottom")
			assert.Equal(t, l.bounds.Dx(), l.view.Dx(), "the view runs edge to edge")
		}
	})
	f := testFonts()
	for _, v := range viewports {
		for _, dpr := range dprs {
			fit := fitCanvas(float64(v.X), float64(v.Y), dpr)
			s := fit.world
			assert.True(t, s == .5 || s >= 1 && s == math.Trunc(s), "%v: %dx%d@%v", s, v.X, v.Y, dpr)
			for _, compact := range []bool{false, true} {
				name := fmt.Sprintf("%dx%d@%v compact=%v", v.X, v.Y, dpr, compact)
				l := screenLayout(fit.ui.X, fit.ui.Y, f, compact)
				w, h := fit.visibleTiles(l.view)
				gain := w / (float64(l.scene.Dx()) / oldTile)
				assert.True(t, gain >= minGain-.02 && gain <= 2*minGain+.05, "%s: %.2f times the tiles across", name, gain)
				assert.GreaterOrEqual(t, h/(float64(l.scene.Dy())/oldTile), gain*.98, name)
			}
		}
	}
}

func TestWorldScaleIsExact(t *testing.T) {
	for _, k := range []float64{1.33, 1.625, 2, 2.25, 3.25, 3.2, 4.5, 4.875, 6.67, 9.75, 13.5} {
		s := worldScale(k)
		assert.True(t, s == .5 || s >= 1 && s == math.Trunc(s), "k=%v: %v", k, s)
		assert.GreaterOrEqual(t, k*oldTile/scenery.Tile/s, minGain, "k=%v shows more", k)
	}
	assert.Equal(t, 1.0, worldScale(640.0/240), "README screenshots draw the art one to one")
	assert.Equal(t, 1.0, worldScale(800.0/240), "a 1280x800 laptop draws the art one to one")
	assert.Equal(t, 2.0, worldScale(6.4), "a 1366x768 screen at twice the density doubles it")
}

func TestArtSizeCoversTheView(t *testing.T) {
	for _, dpr := range dprs {
		fit := fitCanvas(390, 844, dpr)
		for _, r := range []image.Rectangle{box(6, 28, 228, 375), box(0, 0, 1, 1), box(5, 7, 343, 202)} {
			d, a := fit.toDevice(r), fit.artSize(r)
			assert.GreaterOrEqual(t, float64(a.X)*fit.world, float64(d.Dx()))
			assert.Less(t, float64(a.X-1)*fit.world, float64(d.Dx()))
			assert.GreaterOrEqual(t, float64(a.Y)*fit.world, float64(d.Dy()))
			assert.Less(t, float64(a.Y-1)*fit.world, float64(d.Dy()))
		}
	}
}

func TestCanvasFitDrawsAtDeviceResolution(t *testing.T) {
	for _, v := range viewports {
		for _, dpr := range dprs {
			f := fitCanvas(float64(v.X), float64(v.Y), dpr)
			name := fmt.Sprintf("%dx%d@%v", v.X, v.Y, dpr)
			assert.Equal(t, image.Pt(int(float64(v.X)*dpr), int(float64(v.Y)*dpr)), f.device, name)
			ui := f.toDevice(image.Rectangle{Max: f.ui})
			assert.True(t, ui.In(image.Rectangle{Max: f.device}), "%s: %v", name, ui)
			assert.InDelta(t, f.device.X-ui.Max.X, ui.Min.X, 2, "%s: centered across", name)
			assert.InDelta(t, f.device.Y-ui.Max.Y, ui.Min.Y, 2, "%s: centered down", name)
			// Each UI pixel's device pixels map back to it.
			for _, p := range []image.Point{{0, 0}, {17, 33}, {f.ui.X - 1, f.ui.Y - 1}} {
				d := f.toDevice(image.Rectangle{Min: p, Max: p.Add(image.Pt(1, 1))})
				x, y := f.toUI(d.Min.X, d.Min.Y)
				assert.Equal(t, p, image.Pt(x, y), name)
				x, y = f.toUI(d.Max.X-1, d.Max.Y-1)
				assert.Equal(t, p, image.Pt(x, y), name)
			}
		}
	}
}

// The UI takes the canvas's shape, scaled the same both ways, so it fills every canvas,
// however long or square, instead of leaving bars beside it.
func TestCanvasFitFillsTheCanvas(t *testing.T) {
	for _, v := range append(slices.Clone(viewports), image.Pt(7680, 1080), image.Pt(200, 1400)) {
		for _, dpr := range dprs {
			f := fitCanvas(float64(v.X), float64(v.Y), dpr)
			name := fmt.Sprintf("%dx%d@%v", v.X, v.Y, dpr)
			ui := f.toDevice(image.Rectangle{Max: f.ui})
			// Within a UI pixel of every edge; less is lost to whole-pixel rounding.
			assert.LessOrEqual(t, f.device.X-ui.Dx(), int(f.scale)+1, "%s fills across", name)
			assert.LessOrEqual(t, f.device.Y-ui.Dy(), int(f.scale)+1, "%s fills down", name)
			assert.GreaterOrEqual(t, min(f.ui.X, f.ui.Y), 240, name)
		}
	}
}

// Taller landscape UIs keep the controls their usual size at the bottom and give the
// dialogue the extra height, so buttons don't stretch.
func TestTallLandscapeKeepsControlsSize(t *testing.T) {
	f := testFonts()
	usual := screenLayout(426, 240, f, false)
	for _, v := range viewports {
		w, h := uiSize(v.X, v.Y)
		l := screenLayout(w, h, f, false)
		if !l.wide {
			continue
		}
		name := fmt.Sprintf("%dx%d", v.X, v.Y)
		assert.Equal(t, usual.controls.Size(), l.controls.Size(), name)
		assert.Equal(t, h-4, l.controls.Max.Y, "%s: the controls sit at the bottom", name)
		assert.Equal(t, usual.dialogue.Min.Y, l.dialogue.Min.Y, name)
		assert.Equal(t, usual.dialogue.Dy()+h-240, l.dialogue.Dy(), "%s: the dialogue takes the extra height", name)
		assert.Equal(t, l.dialogue.Max.Y+4, l.controls.Min.Y, name)
	}
}

func TestPlaceCardFitsEveryMap(t *testing.T) {
	eachOverworld(t, func(t *testing.T, l layout, f fontSet) {
		if l.wide {
			return
		}
		for _, m := range game.World {
			c := placeCardGeometry(l.view, m.Name, m.Subtitle, f)
			assert.True(t, c.panel.In(l.view), "%s: %v", m.Name, c.panel)
			assert.Equal(t, m.Name, c.nameText)
			assert.LessOrEqual(t, f.title.width(c.nameText), c.name.Dx(), m.Name)
			// The subtitle wraps instead of being cut short: every word is shown.
			assert.Equal(t, m.Subtitle, strings.Join(c.subtitleLines, " "), m.Name)
			assert.LessOrEqual(t, len(c.subtitleLines), placeCardLines, m.Name)
			for _, line := range c.subtitleLines {
				assert.LessOrEqual(t, f.small.width(line), c.subtitle.Dx(), m.Name)
			}
			assert.True(t, c.subtitle.In(c.panel) && c.name.In(c.panel), m.Name)
		}
	})
	assert.Equal(t, 1.0, placeCardAlpha(0))
	assert.Equal(t, 1.0, placeCardAlpha(placeCardShown))
	assert.InDelta(t, .5, placeCardAlpha(placeCardShown+placeCardFade/2), .01)
	assert.Equal(t, 0.0, placeCardAlpha(placeCardShown+placeCardFade))
}

func TestCameraFramesTheMap(t *testing.T) {
	const tile = scenery.Tile
	// A map wider than the view follows the rider and stops at the edges.
	assert.Equal(t, 0, camera(40*tile, 20*tile, 0, 2))
	assert.Equal(t, 15*tile+tile/2-10*tile, camera(40*tile, 20*tile, 0, 15))
	assert.Equal(t, 20*tile, camera(40*tile, 20*tile, 0, 39))
	// A map smaller than the view is centered wherever the rider stands.
	for _, at := range []float64{0, 4, 9} {
		assert.Equal(t, -5*tile, camera(10*tile, 20*tile, 0, at))
	}
	// A covered strip at the bottom lets the camera go far enough to keep the rider above it.
	inset := 6 * tile
	for _, size := range []int{10 * tile, 40 * tile} {
		at := float64(size/tile - 1)
		cam := camera(size, 20*tile, inset, at)
		feet := int(at+1)*tile - cam
		assert.LessOrEqual(t, feet, 20*tile-inset, "size %d", size)
		assert.LessOrEqual(t, cam, size-20*tile+inset)
	}
	// Away from the bottom, the cover changes nothing.
	assert.Equal(t, camera(40*tile, 20*tile, 0, 15), camera(40*tile, 20*tile, inset, 15))
	assert.Equal(t, camera(10*tile, 20*tile, 0, 1), camera(10*tile, 20*tile, inset, 1))
}

func TestSmallRoomsFillTheView(t *testing.T) {
	const tile = scenery.Tile
	for _, v := range viewports {
		for _, dpr := range dprs {
			fit := fitCanvas(float64(v.X), float64(v.Y), dpr)
			w, h := uiSize(v.X, v.Y)
			view := screenLayout(w, h, testFonts(), false).view
			d := fit.toDevice(view)
			name := fmt.Sprintf("%dx%d@%v", v.X, v.Y, dpr)
			// Every interior, from the smallest shop to a gym, is crisp, never smaller than the
			// outdoors, and as large as fits whole.
			for _, size := range []image.Point{{9 * tile, 8 * tile}, {12 * tile, 9 * tile}, {17 * tile, 15 * tile}} {
				s := fit.mapScale(view, size.X, size.Y)
				assert.True(t, s == fit.world || s == math.Trunc(s), "%s: %v", name, s)
				assert.GreaterOrEqual(t, s, fit.world, name)
				if s > fit.world {
					assert.LessOrEqual(t, float64(size.X)*s, float64(d.Dx()), name)
					assert.LessOrEqual(t, float64(size.Y)*s, float64(d.Dy()), name)
				}
				next := math.Floor(s + 1)
				assert.True(t, float64(size.X)*next > float64(d.Dx()) || float64(size.Y)*next > float64(d.Dy()), "%s: %v could be larger", name, size)
			}
			// A town never fits whole, so it keeps the usual scale.
			assert.Equal(t, fit.world, fit.mapScale(view, 32*tile, 19*tile), name)
		}
	}
	// A phone shows a clinic half as large again as before.
	fit := fitCanvas(390, 844, 3)
	w, h := uiSize(390, 844)
	assert.Equal(t, 2.0, fit.world)
	assert.Equal(t, 3.0, fit.mapScale(screenLayout(w, h, testFonts(), false).view, 11*tile, 9*tile))
}

func TestTradeScreenFits(t *testing.T) {
	eachLayout(t, func(t *testing.T, l layout, f fontSet) {
		r := l.menu.Inset(7)
		g := tradeGeometry(l, f)
		separate(t, r, map[string]image.Rectangle{"title": g.title, "Cancel": g.cancel, "status": g.status,
			"give": g.cards[0].card, "receive": g.cards[1].card, "offer": g.offer, "confirm": g.confirm, "notice": g.notice})
		for _, b := range []image.Rectangle{g.cancel, g.offer, g.confirm} {
			target(t, "trade button", b)
		}
		fits(t, f, g.cancel, "Cancel")
		for _, label := range tradeLabels[1:] {
			fits(t, f, g.offer, label)
			fits(t, f, g.confirm, label)
		}
		assert.GreaterOrEqual(t, g.title.Dx(), f.title.width("Trade with ")+f.title.width("Rider 99999"))
		name := 0
		for _, s := range game.Dex {
			name = max(name, f.title.width(s.Name))
		}
		for side, k := range g.cards {
			parts := map[string]image.Rectangle{"label": k.label, "sprite": k.sprite, "emblem": k.emblem,
				"name": k.name, "level": k.level, "bar": k.bar, "hp": k.hp}
			move := 0
			for _, m := range game.Moves {
				move = max(move, f.small.width(m.Name))
			}
			need := emblemBox + emblemGap + move
			if k.pp {
				need += 4 + f.small.width("99/99")
			}
			for i, m := range k.moves {
				parts[fmt.Sprint("move ", i)] = m
				assert.GreaterOrEqual(t, m.Dx(), need, "move %d", i)
			}
			separate(t, k.card.Inset(4), parts)
			assert.Equal(t, k.sprite.Dx(), int(64*k.scale), "card %d sprite", side)
			assert.GreaterOrEqual(t, k.name.Dx(), name, "card %d fits every species name", side)
			assert.GreaterOrEqual(t, k.label.Dx(), f.small.width("You receive")+f.small.width("Confirmed")+6)
		}
		picker := rosterGeometry(l, game.StorageMax, false, f)
		fits(t, f, picker.actions, tradeOfferLabel)
	})
}

func TestTradeTurns(t *testing.T) {
	gift, reply := &game.Monster{ID: 1, Species: 0}, &game.Monster{ID: 4, Species: 1}
	ana := protocol.TradeView{Initiator: true, Partner: protocol.Presence{Name: "Ben"}}
	ben := protocol.TradeView{Partner: protocol.Presence{Name: "Ana"}}
	assert.Equal(t, "Pick a monster to offer Ben.", tradeStatus(ana))
	assert.Equal(t, "Waiting for Ana to pick a monster.", tradeStatus(ben))
	assert.True(t, tradeCanOffer(ana))
	assert.False(t, tradeCanOffer(ben), "Ben answers Ana's offer")

	ana.Mine, ben.Theirs = gift, gift
	assert.Equal(t, "Waiting for Ben to pick a monster.", tradeStatus(ana))
	assert.Contains(t, tradeStatus(ben), "Ana offers "+game.Dex[0].Name)
	assert.True(t, tradeCanOffer(ben))
	assert.False(t, tradeCanConfirm(ana))

	ana.Theirs, ben.Mine = reply, reply
	assert.True(t, tradeCanConfirm(ana))
	assert.False(t, tradeCanConfirm(ben), "Ana confirms first")
	assert.Equal(t, "Waiting for Ana to confirm first.", tradeStatus(ben))

	ana.Confirmed[0], ben.Confirmed[1] = true, true
	assert.False(t, tradeCanConfirm(ana), "no second confirmation")
	assert.Equal(t, "Waiting for Ben to confirm.", tradeStatus(ana))
	assert.True(t, tradeCanConfirm(ben))
	assert.Equal(t, "Ana confirmed. Review, then confirm to trade.", tradeStatus(ben))
}

// Nameplates are drawn finer than the interface's text, but never so fine they're illegible.
// widestGuestName is the generated guest name widest in font f.
func widestGuestName(f *fontMetrics) string {
	return slices.MaxFunc(game.GuestNames(), func(a, b string) int { return cmp.Compare(f.width(a), f.width(b)) })
}

// Every generated guest name shows whole in a directory row, beside Offline.
func TestDirectoryShowsWholeGuestNames(t *testing.T) {
	eachLayout(t, func(t *testing.T, l layout, f fontSet) {
		r := l.menu.Inset(7)
		g := directoryGeometry(r, r.Min.Y+29, r.Max.Y, l.wide)
		name := widestGuestName(f.title)
		for _, row := range g.rows {
			_, room := directoryText(row)
			assert.LessOrEqual(t, f.title.width(name), room-f.small.width("Offline")-5, "%q in %v", name, row)
		}
	})
}

// A generated guest's nameplate stays a small part of the overworld at every screen size.
func TestGuestNameplatesFit(t *testing.T) {
	f := testFonts()
	name := widestGuestName(f.small)
	for _, v := range viewports {
		for _, dpr := range []float64{1, 2, 3} {
			fit := fitCanvas(float64(v.X), float64(v.Y), dpr)
			view := screenLayout(fit.ui.X, fit.ui.Y, f, false).view
			plate := nameplateWidth(f.small.width(name), fit.nameScale())
			assert.LessOrEqual(t, plate, fit.artSize(view).X/2, "%q at %v@%vx", name, v, dpr)
		}
	}
}

func TestNameScale(t *testing.T) {
	for _, v := range []struct{ w, h, dpr float64 }{
		{360, 780, 3}, {390, 844, 3}, {430, 932, 3}, {844, 390, 3}, {820, 1180, 2}, {1280, 800, 1}, {1920, 1080, 1}, {360, 640, 1},
	} {
		f := fitCanvas(v.w, v.h, v.dpr)
		ui := float64(f.nameScale()) * f.world / f.scale
		assert.GreaterOrEqual(t, ui, .6, "%v", v)
		assert.LessOrEqual(t, ui, 1.0, "%v", v)
	}
}

func TestMonsterProfileFits(t *testing.T) {
	widest := func(f *fontMetrics, texts func(yield func(string) bool)) int {
		w := 0
		for s := range texts {
			w = max(w, f.width(s))
		}
		return w
	}
	origins := []string{"Origin unknown", "Starter chosen in Del Mar",
		originText(game.Origin{Kind: game.OriginTraded, From: strings.Repeat("W", 24)})}
	eachLayout(t, func(t *testing.T, l layout, f fontSet) {
		r := l.menu.Inset(7)
		moveNames := widest(f.title, func(yield func(string) bool) {
			for _, mv := range game.Moves {
				yield(mv.Name)
			}
		})
		details := widest(f.small, func(yield func(string) bool) {
			for _, mv := range game.Moves {
				yield(profileMoveDetail(mv))
			}
		})
		xp := widest(f.body, func(yield func(string) bool) {
			for species := range game.Dex {
				m := game.Monster{Species: species, Level: game.MaxLevel - 1}
				_, v := profileXP(m)
				yield(hpNumbers(m.NextXP()-1, m.NextXP()))
				yield(v)
			}
		})
		for moves := range 5 {
			for _, origin := range origins {
				g := profileGeometry(l, moves, origin, f)
				controls := map[string]image.Rectangle{"title": g.title, "back": g.back, "view": g.view, "actions": g.actions, "notice": g.notice}
				target(t, "back", g.back)
				scrolls := g.height > g.view.Dy()
				assert.Equal(t, scrolls, !g.up.Empty(), "scroll buttons only when the profile doesn't fit")
				assert.Equal(t, max(0, g.height-g.view.Dy()), g.maxScroll())
				if scrolls {
					controls["up"], controls["down"] = g.up, g.down
					target(t, "up", g.up)
					target(t, "down", g.down)
					fits(t, f, g.up, scrollUpLabel)
					fits(t, f, g.down, scrollDownLabel)
					assert.Less(t, g.scrollStep(), g.view.Dy(), "a step keeps some of what was shown")
				}
				separate(t, r, controls)
				assert.GreaterOrEqual(t, g.title.Dx(), f.title.width(profileTitle), "the title fits")
				assert.GreaterOrEqual(t, g.view.Dy(), profileSpriteH+12, "the view shows at least the monster")
				partyButtonsFit(t, f, g.actions)
				fits(t, f, g.actions, addLabel)

				content := image.Rect(g.view.Min.X, g.view.Min.Y, g.view.Max.X, g.view.Min.Y+g.height)
				parts := map[string]image.Rectangle{"sprite": g.sprite, "name": g.name, "level": g.level, "kind": g.kind,
					"hp label": g.hp.label, "hp value": g.hp.value, "hp bar": g.hp.bar,
					"xp label": g.xp.label, "xp value": g.xp.value, "xp bar": g.xp.bar,
					"moves": g.movesTitle, "origin title": g.originTitle, "origin": g.origin}
				require.Len(t, g.moves, moves)
				for i, k := range g.moves {
					parts[fmt.Sprintf("move %d", i)] = k.row
					separate(t, k.row, map[string]image.Rectangle{"emblem": k.emblem, "name": k.name, "pp": k.pp, "detail": k.detail})
					assert.GreaterOrEqual(t, k.name.Dx(), moveNames, "every move name fits")
					assert.GreaterOrEqual(t, k.pp.Dx(), f.body.width(profilePP(99, 99)))
					assert.GreaterOrEqual(t, k.detail.Dx(), details, "every type and power fits")
				}
				separate(t, content, parts)
				assert.GreaterOrEqual(t, g.name.Dx(), rosterNameWidth(f), "every species name fits")
				assert.GreaterOrEqual(t, g.level.Dx(), f.body.width(levelText(widestLevel)))
				for _, e := range game.Elements {
					assert.GreaterOrEqual(t, g.kind.Dx(), emblemBox+emblemGap+f.body.width(e+" type"))
				}
				assert.GreaterOrEqual(t, g.hp.value.Dx(), f.body.width(hpNumbers(maxHP(), maxHP())))
				assert.GreaterOrEqual(t, g.xp.value.Dx(), xp)
				assert.GreaterOrEqual(t, g.xp.label.Dx(), f.small.width("XP to "+levelText(widestLevel)))
				assert.GreaterOrEqual(t, g.origin.Dy(), len(f.body.wrap(origin, g.origin.Dx()))*f.body.line(), "the whole origin shows")
			}
		}
		usual := []game.Origin{{Kind: game.OriginStarter, Map: game.Start.Map},
			{Kind: game.OriginTraded, From: strings.Repeat("W", game.MaxNicknameRunes)}}
		for i := range game.World {
			usual = append(usual, game.Origin{Kind: game.OriginCaught, Map: i})
		}
		g := profileGeometry(l, 4, "", f)
		if l.wide {
			for _, o := range usual {
				assert.Zero(t, profileGeometry(l, 4, originText(o), f).maxScroll(), "wide menus show a whole profile: %s", originText(o))
			}
		} else {
			assert.Greater(t, g.movesTitle.Min.Y, g.xp.bar.Max.Y, "one column: who it is, HP and XP, then moves")
			assert.Greater(t, g.originTitle.Min.Y, g.moves[3].row.Max.Y, "and where it came from")
		}
	})
}

func TestOriginText(t *testing.T) {
	for want, o := range map[string]game.Origin{
		"Caught on Overseas Road":   {Kind: game.OriginCaught, Map: 14},
		"Traded from Ana":           {Kind: game.OriginTraded, From: "Ana"},
		"Starter chosen in Del Mar": {Kind: game.OriginStarter, Map: 0},
		"Origin unknown":            {},
	} {
		assert.Equal(t, want, originText(o))
	}
	for _, o := range []game.Origin{{Kind: game.OriginCaught, Map: len(game.World)}, {Kind: game.OriginCaught, Map: -1}, {Kind: game.OriginTraded}, {Kind: 9}} {
		assert.Equal(t, "Origin unknown", originText(o), "%+v", o)
	}
	assert.Equal(t, "Water · Power —", profileMoveDetail(game.Move{Type: game.Water}))
	assert.Equal(t, "Fire · Power 40", profileMoveDetail(game.Move{Type: game.Fire, Power: 40}))
}

// widestHP is the most HP any monster has at widestLevel.
func widestHP() int {
	hp := 0
	for _, d := range game.Dex {
		hp = max(hp, d.HP+4*widestLevel)
	}
	return hp
}

func TestEmoteMenuFitsBesideEmote(t *testing.T) {
	eachOverworld(t, func(t *testing.T, l layout, f fontSet) {
		p := overworldControls(l, f)
		g := emoteMenuGeometry(l, p.emote, f)
		assert.True(t, g.panel.In(l.bounds), "the menu %v is on screen", g.panel)
		assert.False(t, g.panel.Overlaps(p.emote), "the menu leaves Emote uncovered")
		rows := map[string]image.Rectangle{}
		for i, r := range g.rows {
			assert.True(t, r.In(g.panel.Inset(2)), "%q is inside the menu", game.Emotes[i])
			target(t, game.Emotes[i], r)
			fits(t, f, r, game.Emotes[i])
			rows[game.Emotes[i]] = r
		}
		separate(t, g.panel, rows)
	})
}

func TestEmoteBubblesStayInView(t *testing.T) {
	eachOverworld(t, func(t *testing.T, l layout, f fontSet) {
		v := l.view
		w := 0
		for _, e := range game.Emotes {
			w = max(w, f.small.width(e))
		}
		mid := image.Pt((v.Min.X+v.Max.X)/2, (v.Min.Y+v.Max.Y)/2)
		for _, at := range []image.Point{mid, v.Min, {v.Max.X - 1, v.Min.Y + 3}, {v.Min.X + 2, v.Max.Y - 1}, v.Max.Sub(image.Pt(1, 1))} {
			b, tip, text := bubbleGeometry(v, at, w, f)
			assert.True(t, b.In(v), "the bubble over %v is clipped: %v", at, b)
			assert.True(t, tip.In(v), "the tail over %v is clipped: %v", at, tip)
			assert.GreaterOrEqual(t, tip.Y, b.Max.Y, "the tail hangs below the bubble")
			glyphs := image.Rect(text.X, text.Y+f.small.ascent-f.small.cap, text.X+w, text.Y+f.small.ascent)
			assert.True(t, glyphs.In(b.Inset(2)), "the text fits the bubble")
		}
		b, tip, _ := bubbleGeometry(v, mid, w, f)
		assert.Equal(t, mid.X, tip.X, "away from the edges the tail points at the rider")
		assert.Less(t, b.Max.Y, mid.Y, "and the bubble sits above them")
	})
}

func TestStarterPickerLayout(t *testing.T) {
	small := smallSpec.metrics()
	for _, r := range starterCatch + starterReassure + starterAdvice {
		_, ok := small.measure.GlyphAdvance(r)
		require.True(t, ok, "unsupported glyph %q", r)
	}
	eachLayout(t, func(t *testing.T, l layout, f fontSet) {
		s := starterGeometry(l.menu, f)
		inside := l.menu.Inset(2)
		separate(t, inside, map[string]image.Rectangle{"title": s.title, "subtitle": s.subtitle, "Smog": s.cards[0], "Skim": s.cards[1],
			"Burr": s.cards[2], "advice": s.advice.Union(s.tab), "appearance": s.appearance})
		assert.LessOrEqual(t, s.subtitle.Max.Y, s.cards[0].Min.Y, "the cards follow the heading")
		assert.LessOrEqual(t, s.advice.Max.Y, s.appearance.Min.Y, "Appearance is last")
		if s.advice.Min.X < s.cards[2].Max.X {
			assert.GreaterOrEqual(t, s.tab.Min.Y, s.cards[0].Max.Y, "Type advantage follows the cards")
		} else {
			assert.False(t, l.menu.Dx() < 368, "only a wide, short screen puts the panel beside the cards")
		}
		for i, b := range s.buttons {
			assert.True(t, b.In(s.cards[i]))
			fits(t, f, b, game.Dex[i].Name)
			target(t, game.Dex[i].Name, b)
		}
		fits(t, f, s.appearance, "Appearance")
		assert.True(t, s.tab.Min.Y < s.advice.Min.Y && s.tab.Max.Y > s.advice.Min.Y, "the title tab sits on the panel's top edge")
		assert.Greater(t, s.matchups[0].Min.Y, s.tab.Max.Y, "the matchups start below the tab")
		assert.LessOrEqual(t, f.small.width(starterAdvice), s.tab.Dx())
		m := f.body
		if s.smallMatchups {
			m = f.small
		}
		for i, pair := range matchups {
			assert.True(t, s.matchups[i].In(s.advice), "matchup %d", i)
			assert.LessOrEqual(t, matchupWidth(m, pair), s.matchups[i].Dx(), "matchup %d", i)
		}
		assert.True(t, s.divider.In(s.advice))
		assert.Greater(t, s.divider.Min.Y, s.matchups[2].Max.Y)
		assert.GreaterOrEqual(t, s.catchTop, s.divider.Max.Y)
		for _, line := range append(append([]string{}, s.catch...), s.reassure...) {
			assert.LessOrEqual(t, f.small.width(line), s.advice.Dx()-8, line)
		}
		assert.LessOrEqual(t, s.reassureTop+len(s.reassure)*f.small.line(), s.advice.Max.Y-2, "the text stays in the panel")
	})
}

func TestJourneyLayout(t *testing.T) {
	eachLayout(t, func(t *testing.T, l layout, f fontSet) {
		g := journeyGeometry(l, f)
		inside := l.menu.Inset(2)
		separate(t, inside, map[string]image.Rectangle{"title": g.title, "duel": g.cards[0].card, "explore": g.cards[1].card,
			"catch": g.cards[2].card, "start": g.start})
		assert.LessOrEqual(t, f.title.width(journeyTitle)+16, g.title.Dx(), "the title fits its tab")
		fits(t, f, g.start, journeyStart)
		target(t, journeyStart, g.start)
		assert.GreaterOrEqual(t, g.start.Dy(), 32, "Start exploring is a large target")
		m := f.body
		if g.small {
			m = f.small
		}
		for i, k := range g.cards {
			assert.GreaterOrEqual(t, g.start.Min.Y-k.card.Max.Y, journeySlide, "card %d rises into place clear of the button", i)
			assert.Greater(t, k.card.Min.Y, g.title.Max.Y, "card %d follows the title", i)
			separate(t, k.card.Inset(2), map[string]image.Rectangle{"well": k.well, "heading": k.heading, "body": k.body})
			s := iconSize(journeyIcons[i]).Mul(g.iconScale)
			assert.True(t, s.X+8 <= k.well.Dx() && s.Y+8 <= k.well.Dy(), "card %d's icon fits its well with room around it", i)
			assert.Equal(t, len(k.headingLines)*f.title.line(), k.heading.Dy())
			assert.Equal(t, len(k.bodyLines)*m.line(), k.body.Dy())
			assert.Equal(t, journeyHeadings[i], strings.Join(k.headingLines, " "))
			assert.Equal(t, journeyBodies[i], strings.Join(k.bodyLines, " "))
			for _, s := range k.headingLines {
				assert.LessOrEqual(t, f.title.width(s), k.heading.Dx(), s)
			}
			for _, s := range k.bodyLines {
				assert.LessOrEqual(t, m.width(s), k.body.Dx(), s)
			}
			assert.LessOrEqual(t, len(k.headingLines), 2, "card %d's heading reads at a glance", i)
		}
		if l.wide {
			assert.Equal(t, g.cards[0].card.Min.Y, g.cards[2].card.Min.Y, "landscape puts the cards in a row")
			assert.Equal(t, g.cards[0].well.Min.Y, g.cards[2].well.Min.Y, "with their icons level")
		} else {
			assert.Less(t, g.cards[0].card.Max.Y, g.cards[1].card.Min.Y, "portrait stacks the cards")
			assert.GreaterOrEqual(t, g.cards[0].card.Dx(), l.menu.Dx()-20, "and they span the panel")
			assert.GreaterOrEqual(t, g.iconScale, 2, "with large icons")
		}
	})
}
