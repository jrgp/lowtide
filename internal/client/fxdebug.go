//go:build js && wasm

package client

import (
	"encoding/json"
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
// page on screen, whether it waits for Continue, the steps left and the pages read so far.
type dialogueReport struct {
	Text           string
	Waiting, Armed bool
	Steps, Reads   int
	Read           int
}

// bindDialogueDebug lets browser tests follow battle messages, the way the layout report
// lets them find buttons. It reports, and costs nothing until called.
func (c *client) bindDialogueDebug() {
	js.Global().Set("lowtideDialogue", js.FuncOf(func(js.Value, []js.Value) any {
		r := dialogueReport{Steps: len(c.view.steps), Read: c.view.read, Armed: c.view.armed(c.now)}
		for _, s := range c.view.steps {
			if s.reads() {
				r.Reads++
			}
		}
		if r.Steps > 0 && c.view.shown != nil {
			pages, waiting := c.reading()
			r.Text, r.Waiting = pages[c.view.page], waiting
		}
		raw, _ := json.Marshal(r)
		return string(raw)
	}))
}

// panelReport is the open panel as window.lowtidePanel() reports it.
type panelReport struct {
	Panel, Profile string
}

// bindPanelDebug lets browser tests check which panel is open and whose profile it shows.
func (c *client) bindPanelDebug() {
	js.Global().Set("lowtidePanel", js.FuncOf(func(js.Value, []js.Value) any {
		r := panelReport{Panel: c.panel}
		if c.panel == "profile" && c.profile != nil {
			r.Profile = c.profile.Name
		}
		raw, _ := json.Marshal(r)
		return string(raw)
	}))
}
