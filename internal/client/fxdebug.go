//go:build js && wasm

package client

import (
	"encoding/json"
	"image"
	"lowtide/internal/game"
	"net/url"
	"strings"
	"syscall/js"
)

// Developers and the animation smoke open the game with ?fx to count the overworld effects
// drawn, read and cleared through window.lowtideFX(). Players never pay for it.
var fxDebug = func() bool {
	search := js.Global().Get("location").Get("search").String()
	query, err := url.ParseQuery(strings.TrimPrefix(search, "?"))
	return err == nil && query.Has("fx")
}()

// fxSeen counts the frames that drew each effect since the last report.
type fxSeen struct {
	Frames, DoorAjar, DoorOpen, Rustle, Ghost, WalkIn, Ripple, Foam, Sway int
	Flakes                                                                int
	Facing                                                                map[string]int
}

func (c *client) bindFXDebug() {
	if !fxDebug {
		return
	}
	c.seen.Facing = map[string]int{}
	js.Global().Set("lowtideFX", js.FuncOf(func(js.Value, []js.Value) any {
		raw, _ := json.Marshal(c.seen)
		c.seen = fxSeen{Facing: map[string]int{}}
		return string(raw)
	}))
}

// dialogueReport is the battle dialogue as window.lowtideDialogue() reports it: the message
// page on screen, whether it is fully shown and waiting to be read, whether only Continue
// reads it on (Manual), the steps left and the pages read so far, the overworld dialogue
// line (Notice) outside battle and the battle menu's tab (Menu: moves, items or switch).
type dialogueReport struct {
	Text, Notice, Menu     string
	Waiting, Armed, Manual bool
	Steps, Reads           int
	Read                   int
}

// bindDialogueDebug lets browser tests follow battle messages, the way the layout report
// lets them find buttons. It reports, and costs nothing until called.
func (c *client) bindDialogueDebug() {
	js.Global().Set("lowtideDialogue", js.FuncOf(func(js.Value, []js.Value) any {
		r := dialogueReport{Steps: len(c.view.steps), Read: c.view.read, Armed: c.view.armed(c.now), Notice: c.notice.text}
		if p := c.view.shown; p != nil && p.Battle != nil {
			r.Menu = c.sub
		}
		for _, s := range c.view.steps {
			if s.reads() {
				r.Reads++
			}
		}
		if r.Steps > 0 && c.view.shown != nil {
			pages, waiting := c.reading()
			r.Text, r.Waiting = pages[c.view.page], waiting
			s, _ := c.view.current()
			r.Manual = waiting && c.readWait(s, r.Text) < 0
		}
		raw, _ := json.Marshal(r)
		return string(raw)
	}))
}

// panelReport is the open panel as window.lowtidePanel() reports it.
type panelReport struct {
	Panel, Profile string
	// Party or Storage's page, page count and the IDs of the monsters on that page.
	Page, Pages int
	Shown       []int
	// The selected monster, and on its profile where it came from, how far the profile is
	// scrolled and can scroll, and its controls in UI pixels.
	Selected          int
	Origin            string                     `json:",omitempty"`
	Scroll, MaxScroll int                        `json:",omitempty"`
	Controls          map[string]image.Rectangle `json:",omitempty"`
	// Notice is the message shown at the bottom of the menu, if any.
	Notice string `json:",omitempty"`
	// Focus is the button the keyboard has focused, in UI pixels, if any.
	Focus *image.Rectangle `json:",omitempty"`
	// The map's details title and, on the Local map, its rider and trainer markers.
	MapTitle string            `json:",omitempty"`
	Riders   []mapRiderReport  `json:",omitempty"`
	Trainers map[string][2]int `json:",omitempty"`
}

// mapRiderReport is a rider's marker on the Local map, at its centre in UI pixels.
type mapRiderReport struct {
	ID   int64
	Name string
	At   image.Point
}

// bindPanelDebug lets browser tests check which panel is open, whose profile it shows and
// which monsters Party or Storage shows.
func (c *client) bindPanelDebug() {
	js.Global().Set("lowtidePanel", js.FuncOf(func(js.Value, []js.Value) any {
		r := panelReport{Panel: c.panel, Selected: c.selected, Notice: c.notice.text}
		if i := c.input.focus; i >= 0 && i < len(c.input.buttons) {
			r.Focus = &c.input.buttons[i].box
		}
		if c.panel == "atlas" && c.p != nil {
			r.MapTitle, _, _ = c.chartText()
			w, h := c.chartSize()
			for _, m := range c.localRiders() {
				x, y := c.atlas.camera.screen(c.chartViewport(), w, h, (m.X+.5)*4, (m.Y+.5)*4)
				r.Riders = append(r.Riders, mapRiderReport{m.ID, m.Name, image.Pt(int(x), int(y))})
			}
			if c.atlas.mode == localView {
				for _, l := range c.atlas.local.landmarks {
					if l.Icon == game.MarkTrainer {
						if r.Trainers == nil {
							r.Trainers = map[string][2]int{}
						}
						r.Trainers[l.Label] = [2]int{int(l.X), int(l.Y)}
					}
				}
			}
		}
		if c.panel == "profile" && c.profile != nil {
			r.Profile = c.profile.Name
		}
		if p := c.view.shown; p != nil && (c.panel == "party" || c.panel == "storage") {
			list := p.Party
			if c.panel == "storage" {
				list = p.Storage
			}
			g := rosterGeometry(c.layout, len(list), c.panel == "party" && c.trade == nil, uiFonts)
			r.Pages = g.pages(len(list))
			r.Page = min(c.page, r.Pages-1)
			for _, m := range list[min(len(list), r.Page*g.perPage()):min(len(list), (r.Page+1)*g.perPage())] {
				r.Shown = append(r.Shown, m.ID)
			}
		}
		if p := c.view.shown; p != nil && c.panel == "monster" {
			m, stored, ok, g := c.profileOf(p, c.selected)
			r.Scroll, r.MaxScroll = c.monsterScroll, g.maxScroll()
			r.Controls = map[string]image.Rectangle{"back": g.back, "up": g.up, "down": g.down, "view": g.view, "actions": g.actions}
			if ok {
				r.Origin = originText(m.Origin)
				if !stored {
					for i, b := range partyActionButtons(g.actions, uiFonts) {
						r.Controls[partyActions[i]] = b
					}
				}
			}
		}
		raw, _ := json.Marshal(r)
		return string(raw)
	}))
}

// bindControlsDebug lets browser tests tell whether the overworld's controls take actions
// (Working) apart from whether Interact has anything to act on (Interact), whether the emote
// menu is open (Emoting), which emote bubbles the last frame drew (Bubbles), where
// tapping a nearby rider opens them (Riders) and whether the journey screen after the starter
// choice shows, "animating" while its cards fade in and "complete" after (Journey).
func (c *client) bindControlsDebug() {
	js.Global().Set("lowtideControls", js.FuncOf(func(js.Value, []js.Value) any {
		var riders []riderTap
		if p := c.view.shown; p != nil && c.working(p) && c.panel == "" {
			riders = c.riderTaps(p)
		}
		journey := ""
		if c.journeyOn() {
			journey = map[bool]string{false: "animating", true: "complete"}[c.journeyDone()]
		}
		raw, _ := json.Marshal(struct {
			Working, Interact, Emoting bool
			Bubbles                    []shownBubble
			Riders                     []riderTap
			Journey                    string
		}{c.working(c.view.shown), c.talkable(), c.emoting && c.overworldIdle(), c.shownBubbles, riders, journey})
		return string(raw)
	}))
}

// bindConnectionDebug lets browser tests read the connection status the screen shows.
func (c *client) bindConnectionDebug() {
	js.Global().Set("lowtideConnection", js.FuncOf(func(js.Value, []js.Value) any {
		raw, _ := json.Marshal(struct{ Status, Detail string }{c.connection, c.connectionDetail})
		return string(raw)
	}))
}

// bindSoundDebug lets browser tests check which cues played without listening.
func (c *client) bindSoundDebug() {
	js.Global().Set("lowtideSound", js.FuncOf(func(js.Value, []js.Value) any {
		r := soundReport{soundLog: c.sfxLog, Volume: c.snd.volume, Muted: c.snd.muted, Unlocked: c.unlocked}
		if c.audio.Truthy() {
			r.Audio = json.RawMessage(c.audio.Call("stats").String())
		}
		raw, _ := json.Marshal(r)
		return string(raw)
	}))
}
