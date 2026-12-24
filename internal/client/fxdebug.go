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
