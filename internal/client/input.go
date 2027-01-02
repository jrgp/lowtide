//go:build js && wasm

package client

import (
	"errors"
	"fmt"
	"image"
	"lowtide/internal/protocol"
	"strings"
	"syscall/js"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"lowtide/internal/game"
)

type press struct {
	button
	order int
}

type controls struct {
	buttons []button
	// shown is the buttons as the last update left the interface, which is what the
	// frame on screen shows; see pressTarget.
	shown []button
	// disabled are the buttons drawn greyed out; pressing one sounds an error.
	disabled   []image.Rectangle
	touchIDs   []ebiten.TouchID
	pressedIDs []ebiten.TouchID
	restarted  []ebiten.TouchID
	touches    map[ebiten.TouchID]press
	canceled   map[ebiten.TouchID]bool
	mouse      press
	serial     int
	dir        int
	focus      int
	blockKeys  bool
	// hover is whether a mouse, rather than touch or a pen, is over the canvas.
	hover bool
}

func (i *controls) reset() {
	clear(i.touches)
	i.restarted = i.restarted[:0]
	i.mouse = press{}
	i.focus, i.dir = -1, -1
	i.blockKeys = true
}

// dropContinue forgets Continue presses still down, so lifting one that began on a battle
// message that has since read on by itself can't read the message that replaced it.
func (i *controls) dropContinue() {
	for id, p := range i.touches {
		if p.name == "skip" {
			delete(i.touches, id)
		}
	}
	if i.mouse.name == "skip" {
		i.mouse = press{}
	}
}

func (c *client) bindBrowser(doc, canvas js.Value) {
	i := &c.input
	i.touches = make(map[ebiten.TouchID]press)
	i.canceled = make(map[ebiten.TouchID]bool)
	i.reset()
	on := func(target js.Value, event string, fn func(js.Value)) {
		target.Call("addEventListener", event, js.FuncOf(func(_ js.Value, args []js.Value) any { fn(args[0]); return nil }))
	}
	canvas.Call("setAttribute", "aria-label", "Lowtide game. Arrow keys move, E interacts, Tab selects a menu button, Enter confirms.")
	on(js.Global(), "blur", func(js.Value) { i.reset() })
	on(canvas, "blur", func(js.Value) { i.reset() })
	on(doc, "visibilitychange", func(js.Value) { i.reset() })
	// Ebitengine's browser input handles touchend, but not touchcancel.
	on(canvas, "touchcancel", func(e js.Value) {
		touches := e.Get("changedTouches")
		for n := 0; n < touches.Length(); n++ {
			id := ebiten.TouchID(touches.Index(n).Get("identifier").Int())
			delete(i.touches, id)
			i.canceled[id] = true
		}
		i.dir = -1
	})
	for _, event := range []string{"touchstart", "touchend"} {
		on(canvas, event, func(e js.Value) {
			touches := e.Get("changedTouches")
			for n := 0; n < touches.Length(); n++ {
				id := ebiten.TouchID(touches.Index(n).Get("identifier").Int())
				if event == "touchstart" {
					if _, held := i.touches[id]; held || i.canceled[id] {
						delete(i.touches, id)
						i.restarted = append(i.restarted, id)
					}
				}
				delete(i.canceled, id)
			}
		})
	}
	for _, event := range []string{"pointermove", "pointerdown"} {
		on(canvas, event, func(e js.Value) { i.hover = e.Get("pointerType").String() == "mouse" })
	}
	on(canvas, "pointerleave", func(js.Value) { i.hover = false })
	for _, event := range []string{"pointerdown", "touchend", "keydown"} {
		on(canvas, event, func(js.Value) { c.unlocked = true })
	}
}

// The localStorage keys of the browser's preferences: the D-pad ("compact" or "dpad"),
// battle speed ("1x" or "2x") and battle text ("manual" or "auto"). Sound's are in sound.go.
const (
	controlsKey   = "lowtide-controls"
	speedKey      = "lowtide-speed"
	battleTextKey = "lowtide-battle-text"
)

// loadPreferences restores the saved sound volume and mute, battle speed and battle text, and picks whether the
// overworld starts with the D-pad hidden: the player's saved choice, or else hidden when
// the primary pointer is a precise one that can hover, which is a mouse or trackpad on a
// desktop or laptop with a keyboard. Phones and tablets, whose primary pointer is a coarse
// finger that can't hover, start with the D-pad.
func (c *client) loadPreferences() {
	c.snd = loadSoundPrefs(storage("getItem", volumeKey), storage("getItem", soundKey))
	if c.audio.Truthy() {
		c.audio.Call("setGain", c.snd.gain())
	}
	c.fast = storage("getItem", speedKey) == "2x"
	c.autoRead = storage("getItem", battleTextKey) == "auto"
	switch saved := storage("getItem", controlsKey); saved {
	case "compact", "dpad":
		c.padHidden, c.padChosen = saved == "compact", true
		return
	}
	c.padHidden = js.Global().Call("matchMedia", "(hover: hover) and (pointer: fine)").Get("matches").Bool()
}

// storage calls a localStorage method and returns its string result. Browsers can refuse
// storage, for example for blocked third-party data; the preference then lasts for the visit.
func storage(method string, args ...any) (value string) {
	defer func() {
		if err := recover(); err != nil {
			js.Global().Get("console").Call("warn", fmt.Sprint("Lowtide couldn't use saved preferences: ", err))
		}
	}()
	if v := js.Global().Get("localStorage").Call(method, args...); v.Type() == js.TypeString {
		return v.String()
	}
	return ""
}

func (c *client) walkable() bool { return c.overworldIdle() && !c.emoting }

// overworldIdle is whether the rider is in the overworld with nothing else open, where they
// can walk or emote.
func (c *client) overworldIdle() bool {
	return c.p != nil && len(c.p.Party) > 0 && c.p.Battle == nil && c.panel == "" && !c.streakOpen && c.invite == nil && c.trade == nil && len(c.view.steps) == 0 && !c.said().prompt()
}

// interactHeld is whether any key, button or touch that could answer a prompt is down.
func interactHeld() bool {
	for _, k := range []ebiten.Key{ebiten.KeyEnter, ebiten.KeyNumpadEnter, ebiten.KeySpace, ebiten.KeyE} {
		if ebiten.IsKeyPressed(k) {
			return true
		}
	}
	return ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft) || len(ebiten.AppendTouchIDs(nil)) > 0
}

// promptKeys answers a prompt from the keyboard: arrows and Tab move the focus, Enter, Space
// or E answer with the focused response, and Escape closes it without answering.
func (c *client) promptKeys() {
	l := &c.notice
	switch {
	case inpututil.IsKeyJustPressed(ebiten.KeyEscape):
		c.notice = line{}
		c.input.reset()
		c.cue("back")
	case inpututil.IsKeyJustPressed(ebiten.KeyTab):
		if ebiten.IsKeyPressed(ebiten.KeyShift) {
			l.cycle(-1)
		} else {
			l.cycle(1)
		}
	case inpututil.IsKeyJustPressed(ebiten.KeyArrowLeft), inpututil.IsKeyJustPressed(ebiten.KeyArrowUp),
		inpututil.IsKeyJustPressed(ebiten.KeyA), inpututil.IsKeyJustPressed(ebiten.KeyW):
		l.cycle(-1)
	case inpututil.IsKeyJustPressed(ebiten.KeyArrowRight), inpututil.IsKeyJustPressed(ebiten.KeyArrowDown),
		inpututil.IsKeyJustPressed(ebiten.KeyD), inpututil.IsKeyJustPressed(ebiten.KeyS):
		l.cycle(1)
	case inpututil.IsKeyJustPressed(ebiten.KeyEnter), inpututil.IsKeyJustPressed(ebiten.KeyNumpadEnter),
		inpututil.IsKeyJustPressed(ebiten.KeySpace), inpututil.IsKeyJustPressed(ebiten.KeyE):
		c.respond(l.focus)
	}
}

func (i *controls) at(x, y int) button { return buttonAt(i.buttons, image.Pt(x, y)) }

// refusedAt is whether x, y is on a disabled button and no enabled one.
func (i *controls) refusedAt(x, y int) bool {
	for _, r := range i.disabled {
		if image.Pt(x, y).In(r) {
			return i.at(x, y) == button{}
		}
	}
	return false
}

func (i *controls) pressAt(x, y int) press {
	i.serial++
	return press{button: pressTarget(i.shown, i.buttons, image.Pt(x, y)), order: i.serial}
}

// forgetVanished forgets presses on buttons the interface no longer has, other than the
// D-pad's, which steers by wherever the touch is.
func (i *controls) forgetVanished() {
	for id, p := range i.touches {
		if p.op != game.ActMove && !outlasts(p.button, i.buttons) {
			delete(i.touches, id)
		}
	}
	if i.mouse.op != game.ActMove && i.mouse.command != (command{}) && !outlasts(i.mouse.button, i.buttons) {
		i.mouse.button = button{}
	}
}

// snapshot records the buttons of the interface as this update leaves it, for the next
// update to know what the player saw when a press began.
func (c *client) snapshot() {
	i := &c.input
	i.buttons, i.disabled = i.buttons[:0], i.disabled[:0]
	c.interfaceAt(nil)
	i.shown = append(i.shown[:0], i.buttons...)
}

func (i *controls) pressed(b button) bool {
	if i.mouse.button == b {
		return true
	}
	for _, p := range i.touches {
		if p.button == b {
			return true
		}
	}
	return false
}

var moveKeys = [4][2]ebiten.Key{
	{ebiten.KeyArrowDown, ebiten.KeyS}, {ebiten.KeyArrowLeft, ebiten.KeyA},
	{ebiten.KeyArrowRight, ebiten.KeyD}, {ebiten.KeyArrowUp, ebiten.KeyW},
}

func (c *client) updateInput() {
	i := &c.input
	i.dir = -1
	if js.Global().Get("document").Get("hidden").Bool() {
		i.reset()
		return
	}
	if c.emoting && !c.overworldIdle() {
		c.emoting = false
	}
	c.settleJourney()
	held := interactHeld()
	c.notice.release(held)
	c.view.release(held)
	i.buttons, i.disabled = i.buttons[:0], i.disabled[:0]
	c.interfaceAt(nil)
	i.forgetVanished()
	c.syncLinks()
	if c.nicknameInput() {
		i.reset()
		return
	}
	i.pressedIDs = inpututil.AppendJustPressedTouchIDs(i.pressedIDs[:0])
	i.pressedIDs = append(i.pressedIDs, i.restarted...)
	i.restarted = i.restarted[:0]
	if len(i.pressedIDs) > 0 && c.layout.compact && !c.padChosen && c.panel == "" && !c.streakOpen {
		// A touch on a device that started without the D-pad, such as a touchscreen laptop,
		// shows it unless the player chose otherwise. That first touch presses nothing.
		c.padHidden = false
		i.pressedIDs = i.pressedIDs[:0]
	}
	for _, id := range i.pressedIDs {
		if _, exists := i.touches[id]; !exists && !i.canceled[id] && inpututil.TouchPressDuration(id) > 0 {
			x, y := c.touchAt(id)
			if p := i.pressAt(x, y); p.command != (command{}) {
				i.touches[id] = p
				i.focus = -1
			} else if i.refusedAt(x, y) {
				c.cue("error")
			}
		}
	}
	best := 0
	track := func(p press, x, y int) {
		if p.op == game.ActMove && p.order > best {
			if b := i.at(x, y); b.op == game.ActMove {
				i.dir, best = b.arg, p.order
			}
		}
	}
	i.touchIDs = ebiten.AppendTouchIDs(i.touchIDs[:0])
	mx, my := c.cursor()
	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) && len(i.touchIDs) == 0 {
		i.mouse = i.pressAt(mx, my)
		i.focus = -1
		if i.mouse.command == (command{}) && i.refusedAt(mx, my) {
			c.cue("error")
		}
	}
	if !c.streakOpen {
		c.atlasPointer()
	}
	for _, id := range i.touchIDs {
		if p, ok := i.touches[id]; ok {
			x, y := c.touchAt(id)
			track(p, x, y)
		}
	}
	for id, p := range i.touches {
		if inpututil.TouchPressDuration(id) == 0 {
			delete(i.touches, id)
			if inpututil.IsTouchJustReleased(id) && p.op != game.ActMove {
				x, y := c.touchBefore(id)
				if p.button == i.at(x, y) {
					if p.name == "atlas-map" {
						c.atlasTap(image.Pt(x, y))
					} else {
						c.activate(p.command)
					}
					return
				}
			}
		}
	}
	for id := range i.canceled {
		if inpututil.TouchPressDuration(id) == 0 {
			delete(i.canceled, id)
		}
	}
	if ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft) {
		track(i.mouse, mx, my)
	} else if i.mouse.order != 0 {
		p := i.mouse
		i.mouse = press{}
		if p.command != (command{}) && p.op != game.ActMove && p.button == i.at(mx, my) {
			if p.name == "atlas-map" {
				c.atlasTap(image.Pt(mx, my))
			} else {
				c.activate(p.command)
			}
			return
		}
	}
	if c.keyboard() {
		return
	}
	if i.dir >= 0 {
		c.send(game.ActMove, i.dir)
	}
}

func (c *client) keyboard() bool {
	i := &c.input
	dir := -1
	for d, keys := range moveKeys {
		if ebiten.IsKeyPressed(keys[0]) || ebiten.IsKeyPressed(keys[1]) {
			dir = d
			break
		}
	}
	if dir == -1 {
		i.blockKeys = false
	}
	if c.prompting() {
		c.promptKeys()
		return true
	}
	if c.journeyOn() && c.journeyKeys(dir) {
		return true
	}
	if !c.streakOpen && inpututil.IsKeyJustPressed(ebiten.KeyM) {
		c.activate(named("atlas"))
		return true
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
		c.activate(named("back"))
		return true
	}
	if !c.streakOpen && c.atlasKey(dir) {
		return true
	}
	if c.rosterKeys() {
		return true
	}
	switch {
	case inpututil.IsKeyJustPressed(ebiten.KeyT) && c.overworldIdle():
		c.activate(named("emote"))
		if c.emoting {
			// The menu's first preset, after the backdrop that closes it.
			i.focus = 1
		}
		return true
	case inpututil.IsKeyJustPressed(ebiten.KeyP) && c.walkable():
		c.activate(command{name: "party"})
		return true
	case inpututil.IsKeyJustPressed(ebiten.KeyB) && c.walkable():
		c.activate(command{name: "bag"})
		return true
	case inpututil.IsKeyJustPressed(ebiten.KeyEnter), inpututil.IsKeyJustPressed(ebiten.KeySpace), inpututil.IsKeyJustPressed(ebiten.KeyE):
		if c.streakOpen {
			c.activate(named("streak"))
		} else if len(c.view.steps) != 0 {
			c.activate(command{name: "skip"})
		} else if i.focus >= 0 && i.focus < len(i.buttons) && i.buttons[i.focus].op != game.ActMove {
			c.activate(i.buttons[i.focus].command)
		} else if c.walkable() {
			if !c.revealNotice() && c.talkable() {
				c.send(game.ActTalk, 0)
			}
		} else if c.view.shown != nil && len(c.view.shown.Party) == 0 {
			c.send(game.ActStarter, 0)
		}
		return true
	}
	n := len(i.buttons)
	if n > 0 {
		switch {
		case inpututil.IsKeyJustPressed(ebiten.KeyTab):
			delta := 1
			if ebiten.IsKeyPressed(ebiten.KeyShift) {
				delta = -1
			}
			i.cycle(delta)
			return true
		case !c.walkable() && (inpututil.IsKeyJustPressed(ebiten.KeyArrowLeft) || inpututil.IsKeyJustPressed(ebiten.KeyArrowUp)):
			i.cycle(-1)
			return true
		case !c.walkable() && (inpututil.IsKeyJustPressed(ebiten.KeyArrowRight) || inpututil.IsKeyJustPressed(ebiten.KeyArrowDown)):
			i.cycle(1)
			return true
		}
	}
	if c.walkable() && !i.blockKeys && dir >= 0 && i.dir < 0 {
		i.dir = dir
		i.focus = -1
	}
	return false
}

func (i *controls) cycle(delta int) {
	n := len(i.buttons)
	if i.focus == -1 && delta == 1 && n > 1 {
		// In a menu, start at the first game action rather than the sound toggle.
		i.focus = 0
	}
	for range n {
		if i.focus == -1 && delta == -1 {
			i.focus = 0
		}
		i.focus = (i.focus + delta + n) % n
		if b := i.buttons[i.focus]; b.op != game.ActMove && b.name != "atlas-map" && b.name != "emote-close" && b.name != "journey-skip" {
			return
		}
	}
	i.focus = -1
}

func (c *client) activate(cmd command) {
	if cmd.name == "streak" && c.streak != nil || c.streakOpen && cmd.name == "back" {
		c.streakOpen = !c.streakOpen
		c.input.reset()
		return
	}
	if c.streakOpen && cmd.name != "mute" {
		return
	}
	if cmd.name == "journey-skip" || cmd.name == "journey-start" {
		c.journeyCommand(cmd)
		return
	}
	if c.emoting {
		// Any choice closes the emote menu; only a preset sends.
		c.emoting = false
		c.input.reset()
		if cmd.op != game.ActEmote {
			return
		}
	} else if cmd.name == "emote" {
		if c.overworldIdle() {
			c.emoting = true
			c.input.reset()
			c.cue("select")
		}
		return
	}
	if c.npcDialogueActive() && (cmd.name == "main" || cmd.op == game.ActOnline || cmd.op == game.ActInteract) {
		return
	}
	if cmd.name == "atlas" {
		if c.panel == "atlas" {
			c.closeAtlas()
		} else {
			c.openAtlas()
		}
		return
	}
	if strings.HasPrefix(cmd.name, "atlas-") {
		c.atlasCommand(cmd.name)
		return
	}
	if cmd.name == "back" && c.panel == "atlas" {
		c.closeAtlas()
		return
	}
	switch cmd.name {
	case "respond":
		if c.prompting() {
			c.respond(cmd.arg)
		}
		return
	case "emblem":
		c.tapped, c.tappedUntil = cmd.arg, c.now.Add(1600*time.Millisecond)
		return
	case "controls":
		c.padHidden, c.padChosen = !c.padHidden, true
		value := "dpad"
		if c.padHidden {
			value = "compact"
		}
		storage("setItem", controlsKey, value)
		c.cue("select")
		return
	case "nickname":
		js.Global().Get("lowtideNickname").Call("open")
		return
	case "appearance":
		if c.p != nil && c.p.Battle == nil && len(c.view.steps) == 0 {
			c.panel = "appearance"
			c.nicknameStatus("")
			c.page = 0
			id := game.RiderLook(c.p.ID, c.p.Appearance).ID
			for i, look := range game.Looks {
				if look.ID == id {
					c.page = i
					break
				}
			}
			c.input.reset()
		}
		return
	case "resume":
		select {
		case c.resume <- struct{}{}:
		default:
		}
		c.connection, c.connectionDetail = "Connecting", ""
		return
	case "read":
		c.revealNotice()
		return
	case "credits", "docs":
		// The links laid over these buttons open them in a new tab; see syncLinks.
		return
	case "diagnostics":
		c.toggleDiagnostics()
		return
	case "link":
		// Leaving the game is the sign-in flow: Discord returns to the server, which links
		// this browser's guest and reopens the game.
		if !c.guest {
			return
		}
		c.cue("select")
		linkDiscord()
		return
	case "logout":
		if c.signingOut.Swap(true) {
			return
		}
		c.cue("select")
		go func() {
			if _, err := fetch("/auth/logout", "POST", 204); err != nil && !errors.Is(err, errSignedOut) {
				c.signingOut.Store(false)
				c.network <- networkEvent{message: protocol.Message{Kind: protocol.Error, Error: "Couldn't log out. Check your connection and try again."}}
				return
			}
			signIn()
		}()
		return
	case "mute":
		c.setSound(c.snd.toggled())
		c.cue("select")
		return
	case "volume":
		// The new volume previews with the menu tick.
		c.setSound(c.snd.stepped())
		c.cue("select")
		return
	case "speed":
		c.fast = !c.fast
		storage("setItem", speedKey, map[bool]string{false: "1x", true: "2x"}[c.fast])
		c.cue("select")
		return
	case "battle-text":
		c.autoRead = !c.autoRead
		storage("setItem", battleTextKey, map[bool]string{false: "manual", true: "auto"}[c.autoRead])
		c.cue("select")
		return
	case "skip":
		c.advance(true)
		return
	}
	if len(c.view.steps) != 0 || c.p == nil {
		return
	}
	if cmd.op == game.ActProfile || cmd.op >= game.ActRecords && cmd.op <= game.ActDirectoryProfile {
		c.asking = c.panel
		c.submit(cmd.op, cmd.arg, cmd.turn)
		return
	}
	if cmd.op == game.ActResetNickname {
		c.submitNickname(protocol.Intent{Op: cmd.op})
		return
	}
	if cmd.op != 0 {
		c.send(cmd.op, cmd.arg)
		return
	}
	switch cmd.name {
	case "moves", "items", "item-info", "switch":
		c.sub = cmd.name
	case "tonic":
		c.sub, c.tonicItem = cmd.name, cmd.arg
	case "use":
		// The picker shows only the results of its own picks.
		c.panel, c.tonicItem, c.selected, c.notice = cmd.name, cmd.arg, -1, line{}
	case "party", "storage", "bag", "main", "settings", "guide", "account", "catalog", "lessons":
		c.panel = cmd.name
		c.page, c.selected = 0, -1
	case "records":
		c.asking = c.panel
		q := c.recordsQuery(0, 0)
		c.submit(q.op, q.arg, q.turn)
		return
	case "select":
		c.selected = cmd.arg
	case "monster":
		// A fresh profile shows only the results of actions taken on it.
		c.monsterFrom, c.panel, c.selected, c.monsterScroll, c.notice = c.panel, "monster", cmd.arg, 0, line{}
	case "scroll":
		c.monsterScroll = cmd.arg
	case "page":
		c.page, c.selected = cmd.arg, -1
	case "directory-online":
		c.directory, c.page, c.notice = nil, 0, line{}
	case "back":
		if c.p.Battle != nil {
			c.sub = battleBack(c.sub)
		} else if c.trade != nil && c.panel != "" {
			c.panel, c.page, c.selected = "", 0, -1
		} else if c.trade != nil {
			c.send(game.ActTradeCancel, c.trade.ID)
		} else if parent, ok := c.parentPanel(); ok {
			// A monster's profile returns to its card, still selected, on the same page.
			if c.panel != "monster" {
				c.selected = -1
			}
			c.panel = parent
			if parent == "main" || parent == "settings" {
				c.page = 0
			}
		} else if c.invite != nil {
			op := game.ActDecline
			if c.invite.Outgoing {
				op = game.ActCancelInvite
			}
			c.send(op, int(c.invite.Rider.ID))
		} else {
			c.notice = line{}
		}
	default:
		return
	}
	c.input.reset()
	if cmd.name == "back" {
		c.cue("back")
	} else {
		c.cue("select")
	}
}

// parentPanel is where Back leads from the open panel outside battles, and whether one is open.
func (c *client) parentPanel() (string, bool) {
	switch c.panel {
	case "":
		return "", false
	case "guide", "catalog", "lessons", "record":
		return "main", true
	case "account":
		return "settings", true
	case "appearance":
		if len(c.p.Party) > 0 {
			return "settings", true
		}
	case "online":
		return c.onlineFrom, true
	case "rider":
		return c.riderFrom, true
	case "history":
		return c.historyFrom, true
	case "duel":
		return "history", true
	case "profile":
		return c.profileFrom, true
	case "monster":
		return c.monsterFrom, true
	case "use":
		return "bag", true
	}
	return "", true
}

// cursor, touchAt and touchBefore convert pointers, reported in device pixels, to UI pixels.
func (c *client) cursor() (int, int) {
	return c.fit.toUI(ebiten.CursorPosition())
}

func (c *client) touchAt(id ebiten.TouchID) (int, int) {
	return c.fit.toUI(ebiten.TouchPosition(id))
}

func (c *client) touchBefore(id ebiten.TouchID) (int, int) {
	return c.fit.toUI(inpututil.TouchPositionInPreviousTick(id))
}

// rosterKeys pages through Party or Storage with Page Up/Down or the mouse wheel.
func (c *client) rosterKeys() bool {
	if c.panel == "monster" && c.p != nil && c.p.Battle == nil {
		return c.profileKeys()
	}
	if c.panel != "party" && c.panel != "storage" || c.p == nil || c.p.Battle != nil {
		c.rosterWheel = 0
		return false
	}
	_, scroll := ebiten.Wheel()
	c.rosterWheel += scroll
	step := 0
	switch {
	case inpututil.IsKeyJustPressed(ebiten.KeyPageDown) || c.rosterWheel <= -1:
		step = 1
	case inpututil.IsKeyJustPressed(ebiten.KeyPageUp) || c.rosterWheel >= 1:
		step = -1
	}
	if step == 0 {
		return false
	}
	c.rosterWheel = 0
	page := min(c.page, c.rosterPages-1) + step
	if page >= 0 && page < c.rosterPages {
		c.activate(choice("page", page))
	}
	return true
}

// profileKeys scrolls a monster's profile with Page Up/Down, Home and End, the mouse wheel
// or a finger dragged across it.
func (c *client) profileKeys() bool {
	p := c.view.shown
	if p == nil {
		return false
	}
	_, _, _, g := c.profileOf(p, c.selected)
	scroll := c.monsterScroll
	for _, id := range ebiten.AppendTouchIDs(nil) {
		x, y := c.touchAt(id)
		if _, before := c.touchBefore(id); inpututil.TouchPressDuration(id) > 1 && image.Pt(x, y).In(g.view) {
			scroll += before - y
		}
	}
	_, wheel := ebiten.Wheel()
	c.rosterWheel += wheel * 24
	scroll -= int(c.rosterWheel)
	c.rosterWheel -= float64(int(c.rosterWheel))
	keyed := true
	switch {
	case inpututil.IsKeyJustPressed(ebiten.KeyPageDown):
		scroll += g.scrollStep()
	case inpututil.IsKeyJustPressed(ebiten.KeyPageUp):
		scroll -= g.scrollStep()
	case inpututil.IsKeyJustPressed(ebiten.KeyHome):
		scroll = 0
	case inpututil.IsKeyJustPressed(ebiten.KeyEnd):
		scroll = g.maxScroll()
	default:
		keyed = false
	}
	c.monsterScroll = max(0, min(scroll, g.maxScroll()))
	return keyed
}
