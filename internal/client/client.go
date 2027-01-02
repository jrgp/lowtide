//go:build js && wasm

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/png"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"syscall/js"
	"time"

	"github.com/coder/websocket"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/vmihailenco/msgpack/v5"
	"lowtide/internal/game"
	"lowtide/internal/protocol"
	"lowtide/internal/scenery"
)

var origin = js.Global().Get("location").Get("origin").String()

type asset struct {
	key  string
	data image.Image
	err  error
}

type status struct {
	wire    *websocket.Conn
	message string
	detail  string
	discord string
	guest   bool
}

type networkEvent struct {
	status  *status
	message protocol.Message
}

type client struct {
	p                           *game.Player
	view                        presentation
	invite                      *protocol.Challenge
	trade                       *protocol.TradeView
	inviteUntil, duelUntil      time.Time
	online                      int
	riders                      []protocol.Presence
	directory                   *protocol.DirectoryPage
	profile                     *protocol.Profile
	profileFrom                 string
	duelResult                  *game.DuelSummary
	records                     *protocol.RecordPage
	history                     *protocol.HistoryPage
	detail                      *game.DuelDetail
	streak                      *game.StreakStatus
	streakOpen                  bool
	streakReset, streakNoticeAt time.Time
	streakNotice                string
	asking, historyFrom         string
	onlineFrom, riderFrom       string
	remoteTick                  int64
	remoteAt                    time.Time
	revision                    string
	build                       string
	wire                        *websocket.Conn
	network                     chan networkEvent
	resume                      chan struct{}
	out                         chan protocol.Intent
	awaiting, noticeAt          time.Time
	panel, sub                  string
	// tonicItem is the item whose picker the "tonic" battle sub-menu or "use" panel is.
	tonicItem int
	notice    line
	tooltip   tooltip
	// tapped is the battle card whose type emblem was last tapped, named until tappedUntil.
	tapped                       int
	tappedUntil                  time.Time
	emblems                      [len(game.Elements)]*ebiten.Image
	iconCache                    map[iconKey]*ebiten.Image
	caughtBadge                  *ebiten.Image
	connection, connectionDetail string
	discord                      string
	// guest is whether the rider has no Discord account, and remind whether to suggest
	// linking one once nothing else is on screen, after the first badge.
	guest, remind                 bool
	nicknameFeedback              string
	nicknameVisible, linksVisible bool
	page, selected                int
	// rosterPages is how many pages Party or Storage took when last drawn, and rosterWheel
	// the mouse wheel's travel toward the next page, so the wheel and Page Up/Down can page.
	rosterPages int
	rosterWheel float64
	// monsterFrom is the tab, Party or Storage, a monster's profile was opened from, and
	// monsterScroll how far down the profile is scrolled, in UI pixels.
	monsterFrom    string
	monsterScroll  int
	noticePage     int
	unlocked, fast bool
	snd            soundPrefs
	// autoRead reads battle messages on by themselves instead of waiting for Continue.
	autoRead        bool
	soundPrefetched bool
	// battleSounds is the battle state whose move sounds were last fetched; a new state may
	// bring a new foe with other moves.
	battleSounds *game.Battle
	signingOut   atomic.Bool
	atlas        atlasView
	images       map[string]*ebiten.Image
	pending      map[string]time.Time
	results      chan asset
	// audio is web/sound.js's window.lowtideAudio, which fetches, decodes and plays the
	// cues with Web Audio: only cue names and the volume pass to it.
	audio            js.Value
	sfxLog           soundLog
	frame, world, ui *ebiten.Image
	scenes           map[int]*scene
	actors           map[int64]remoteActor
	walk             walkers
	fx               effects
	seen             fxSeen
	flake            *ebiten.Image
	flakeOp          ebiten.DrawImageOptions
	move             movement
	diag             diagnostics
	sprites          map[spriteSource]*ebiten.Image
	objects          []scenery.Sprite
	tags             []tag
	// self is where the rider's own emote bubble points, as a tag without a name.
	self tag
	// beckoners are the NPCs in view showing an emote, as tags keyed by npcBubble.
	beckoners []tag
	// bubbles are the emotes riders on this map are showing, and emoting is whether the
	// emote menu is open.
	bubbles      bubbles
	emoting      bool
	journey      journey
	shownBubbles []shownBubble
	layout       layout
	input        controls
	now          time.Time
	// padHidden is whether the overworld shows the compact toolbar instead of the D-pad;
	// padChosen is whether that is the player's saved choice rather than the device default.
	padHidden, padChosen bool
	// fit is how the UI fills the canvas.
	fit canvasFit
	// worldFit is fit with the scale the shown map is drawn at (mapScale).
	worldFit canvasFit
	// placeAt is when the rider arrived on placeMap, which the place card names for a moment.
	placeMap int
	placeAt  time.Time
	// lift is how far the camera eases down to keep the rider above portrait's dialogue box.
	lift   float64
	liftAt time.Time
}

func Run() error {
	c := &client{
		connection: "Connecting", selected: -1, sub: "moves", network: make(chan networkEvent, 32), resume: make(chan struct{}, 1), out: make(chan protocol.Intent, 8),
		atlas: atlasView{data: game.WorldAtlas()}, images: make(map[string]*ebiten.Image), pending: make(map[string]time.Time),
		results: make(chan asset, 16), audio: js.Global().Get("lowtideAudio"), actors: make(map[int64]remoteActor), scenes: make(map[int]*scene), walk: walkers{m: -1},
	}
	doc := js.Global().Get("document")
	canvas := doc.Call("querySelector", "canvas")
	viewports := doc.Call("querySelectorAll", `meta[name="viewport"]`)
	for i := 0; i < viewports.Get("length").Int(); i++ {
		viewports.Index(i).Set("content", "width=device-width, initial-scale=1")
	}
	c.revision = doc.Call("querySelector", `meta[name="assets-version"]`).Get("content").String()
	c.build = doc.Call("querySelector", `meta[name="client-build"]`).Get("content").String()
	c.bindBrowser(doc, canvas)
	c.loadPreferences()
	c.bindFXDebug()
	c.bindDialogueDebug()
	c.bindPanelDebug()
	c.bindSoundDebug()
	c.bindControlsDebug()
	c.bindConnectionDebug()
	doc.Call("getElementById", "boot-status").Set("hidden", true)
	canvas.Call("focus")
	go c.connect()
	// iOS Safari can report document.hasFocus() as false for a canvas-only page, which
	// would freeze Ebitengine on its first frame. Input pauses while the page is hidden.
	ebiten.SetRunnableOnUnfocused(true)
	ebiten.SetTPS(60)
	// Draw paints every pixel of the screen each frame.
	ebiten.SetScreenClearedEveryFrame(false)
	return ebiten.RunGame(c)
}

func (c *client) connect() {
	pace := newRetry()
	for {
		// The server authenticates the WebSocket too; this check only lets an expired
		// session return to the sign-in page instead of retrying forever.
		raw, err := fetch("/auth/session?build="+url.QueryEscape(c.build), "GET", 200)
		if errors.Is(err, errSignedOut) {
			c.network <- networkEvent{status: &status{nil, "Signing in", "Your session ended. Returning to sign-in…", "", false}}
			signIn()
			return
		}
		var account struct {
			Discord string
			Guest   bool
		}
		if err == nil {
			err = json.Unmarshal(raw, &account)
		}
		var wire *websocket.Conn
		if err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			wire, _, err = websocket.Dial(ctx, "ws"+strings.TrimPrefix(origin, "http")+"/play?build="+url.QueryEscape(c.build), nil)
			cancel()
			if err != nil {
				// Browsers hide the handshake status; the server log records the reason.
				err = fmt.Errorf("%w: %w", errRefused, err)
			}
		}
		if err == nil {
			wire.SetReadLimit(128 << 10)
			for len(c.out) > 0 {
				<-c.out
			}
			c.network <- networkEvent{status: &status{wire, "Online", "", account.Discord, account.Guest}}
			began := time.Now()
			err = c.connected(wire)
			wire.CloseNow()
			pace.lasted(time.Since(began))
			if errors.Is(err, errUpdate) {
				if reloadedFrom() == c.build || !setReloadedFrom(c.build) {
					// Reloading already brought back this same build, perhaps from a cache,
					// or the tab can't remember reloading; another reload could loop.
					c.network <- networkEvent{status: &status{nil, "Outdated", "A new version of Lowtide is available, but this page couldn't load it. Reload the page to try again.", "", false}}
					return
				}
				c.network <- networkEvent{status: &status{nil, "Updating", "A new version of Lowtide is available. Reloading…", "", false}}
				time.Sleep(time.Second)
				js.Global().Get("location").Call("reload")
				return
			}
			if errors.Is(err, errReplaced) {
				// Reconnecting automatically would take the rider back from the newer tab or device.
				select {
				case <-c.resume:
				default:
				}
				c.network <- networkEvent{status: &status{nil, "Paused", "Lowtide was opened in another tab or on another device.", "", false}}
				<-c.resume
				continue
			}
		}
		wait := pace.failed()
		js.Global().Get("console").Call("warn", "Lowtide connection: "+err.Error())
		detail := ""
		if pace.failures >= 3 {
			reason := "Can't reach the server. Check that this device is on the same network."
			if errors.Is(err, errRefused) {
				reason = "The server refused the game connection."
			} else if errors.Is(err, errSilent) {
				reason = "The server stopped responding."
			} else if wire != nil {
				reason = "The connection keeps closing."
			}
			detail = fmt.Sprintf("%s Still trying (attempt %d).", reason, pace.failures)
		}
		c.network <- networkEvent{status: &status{nil, "Reconnecting", detail, "", false}}
		time.Sleep(wait)
	}
}

var (
	errReplaced = errors.New("rider opened elsewhere")
	errUpdate   = errors.New("client update required")
	errRefused  = errors.New("game connection refused")
	errSilent   = errors.New("no reply from the server")
)

func (c *client) connected(wire *websocket.Conn) error {
	ctx, cancel := context.WithCancel(context.Background())
	writerDone := make(chan struct{})
	defer func() { cancel(); <-writerDone }()
	go func() {
		defer close(writerDone)
		for {
			select {
			case <-ctx.Done():
				return
			case i := <-c.out:
				b, err := protocol.Encode(i)
				if err == nil {
					err = wire.Write(ctx, websocket.MessageBinary, b)
				}
				if err != nil {
					cancel()
					return
				}
				if c.diag.enabled.Load() {
					c.diag.sent.Add(1)
					if i.Op == game.ActMove {
						c.diag.moves.Add(1)
					}
				}
			}
		}
	}()
	first := true
	for {
		readCtx, stop := ctx, context.CancelFunc(func() {})
		if first {
			// The server sends the rider's state immediately; a silent socket is a stalled connection.
			readCtx, stop = context.WithTimeout(ctx, 10*time.Second)
		}
		typ, raw, err := wire.Read(readCtx)
		stop()
		if err != nil {
			if first && errors.Is(err, context.DeadlineExceeded) {
				return errSilent
			}
			return err
		}
		var m protocol.Message
		if typ != websocket.MessageBinary {
			return fmt.Errorf("unexpected non-binary message")
		}
		if err = msgpack.Unmarshal(raw, &m); err != nil {
			return err
		}
		if m.Kind == protocol.Replaced {
			return errReplaced
		}
		if m.Kind == protocol.UpdateRequired {
			return errUpdate
		}
		if first {
			setReloadedFrom("")
			first = false
		}
		if c.diag.enabled.Load() {
			c.diag.received.Add(1)
		}
		select {
		case c.network <- networkEvent{message: m}:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// reloadKey remembers, for this tab, the client build that last reloaded to update, so a
// reload that brings back the same build stops instead of looping. boot.js shares it.
const reloadKey = "lowtide-reloaded-build"

func reloadedFrom() (build string) {
	defer func() { recover() }() // Storage can be disabled.
	if v := js.Global().Get("sessionStorage").Call("getItem", reloadKey); v.Type() == js.TypeString {
		build = v.String()
	}
	return build
}

// setReloadedFrom reports whether the tab stored build.
func setReloadedFrom(build string) (ok bool) {
	defer func() { recover() }()
	storage := js.Global().Get("sessionStorage")
	if build == "" {
		storage.Call("removeItem", reloadKey)
	} else {
		storage.Call("setItem", reloadKey, build)
	}
	return true
}

// assetPath is key's URL for this build's artwork; the revision is in the path so a CDN
// that ignores query strings still fetches new artwork after a deploy.
func (c *client) assetPath(key string) string {
	if c.revision == "" {
		return "/assets/" + key
	}
	return "/assets/" + c.revision + "/" + key
}

func (c *client) load(key string) {
	if until, ok := c.pending[key]; ok && (until.IsZero() || time.Now().Before(until)) {
		return
	}
	if c.images[key] != nil {
		return
	}
	c.pending[key] = time.Time{}
	go func() {
		raw, err := fetch(c.assetPath(key), "GET", 200)
		r := asset{key: key, err: err}
		if err == nil {
			r.data, _, r.err = image.Decode(bytes.NewReader(raw))
		}
		c.results <- r
	}()
}

func (c *client) loaded(a asset) {
	if a.err != nil {
		c.pending[a.key] = time.Now().Add(time.Second * 3)
		js.Global().Get("console").Call("warn", a.err.Error())
		return
	}
	delete(c.pending, a.key)
	c.images[a.key] = ebiten.NewImageFromImage(a.data)
	c.diag.textures++
}

func (c *client) preload(p *game.Player) {
	if p == nil {
		return
	}
	if len(p.Party) == 0 {
		c.load("scene-0.png")
		for i := range 3 {
			c.load(spriteKey(i))
		}
	}
	if b := p.Battle; b != nil {
		c.load(battleScene(p))
		c.load(spriteKey(p.Party[b.Active].Species))
		c.load(spriteKey(b.Foes[b.Enemy].Species))
	}
}

func (c *client) ready(p *game.Player) bool {
	if p == nil || len(p.Party) == 0 {
		return true
	}
	if b := p.Battle; b != nil {
		return c.images[battleScene(p)] != nil && c.images[spriteKey(p.Party[b.Active].Species)] != nil && c.images[spriteKey(b.Foes[b.Enemy].Species)] != nil
	}
	return c.sceneReady(p)
}

func (c *client) send(op, arg int) {
	if c.p != nil {
		c.submit(op, arg, c.p.Turn)
	}
}

func (c *client) submit(op, arg, turn int) {
	if c.wire == nil || c.p == nil || len(c.view.steps) != 0 || !c.awaiting.IsZero() || !c.ready(c.view.shown) {
		return
	}
	if (op == game.ActTravelMap || op == game.ActTravelPlayer) &&
		(c.p.Battle != nil || c.invite != nil || c.trade != nil || c.npcDialogueActive()) {
		return
	}
	now := c.now
	intent := protocol.Intent{Op: op, Arg: arg, Turn: turn}
	switch op {
	case game.ActAccept, game.ActDecline, game.ActCancelInvite:
		if c.invite == nil {
			return
		}
		intent.Turn = c.invite.ID
	case game.ActTradeOffer, game.ActTradeConfirm, game.ActTradeCancel:
		if c.trade == nil {
			return
		}
		intent.Turn = c.trade.ID
	case game.ActAttack, game.ActSwitch, game.ActFlee:
		if b := c.p.Battle; b != nil && b.Duel {
			intent.Match = b.MatchID
		}
	}
	var dest game.Pos
	if op == game.ActMove {
		if !c.walkable() {
			return
		}
		var ok bool
		dest, ok = c.move.candidate(c.here(c.p.Pos.Map), arg, now)
		if !ok {
			return
		}
		intent.Seq = c.move.seq + 1
	}
	select {
	case c.out <- intent:
		if op == game.ActMove {
			from := c.move.local.Pos
			start := c.move.predict(dest, arg, now)
			if dest.Map != from.Map {
				if c.fx.enter(from, arg, now) {
					c.cue("door")
				}
			} else {
				c.fx.stepped(from, dest, start)
			}
		} else {
			c.awaiting = now.Add(5 * time.Second)
		}
		if op == game.ActStarter {
			c.journey.pending = true
		}
	default:
		c.say("", "Connection busy. Try again.")
		c.cue("error")
	}
}

func (c *client) message(m protocol.Message) {
	switch m.Kind {
	case protocol.TrainerName:
		if m.Error != "" {
			c.awaiting = time.Time{}
			c.nicknameStatus(m.Error)
			c.cue("error")
		} else if m.Name != nil {
			c.applyNickname(*m.Name)
		}
	case protocol.GameplayStreak:
		if v := m.Streak; v != nil {
			c.streak = v
			c.streakReset = c.now.Add(time.Duration(v.ResetMS-v.ServerMS) * time.Millisecond)
			if v.SnareAwarded || v.XPActivated {
				c.streakNotice = "+1 daily Snare"
				if v.XPActivated {
					c.streakNotice = fmt.Sprintf("%gx XP active", v.XPMultiplier)
					if v.SnareAwarded {
						c.streakNotice = "+1 Snare · " + c.streakNotice
					}
				}
				c.streakNoticeAt = c.now.Add(4 * time.Second)
			}
		}
	case protocol.State:
		if m.Player == nil || !knownMap(m.Player.Pos.Map) {
			return
		}
		old := c.p
		c.p = m.Player
		if c.guest && old != nil && badges(old) == 0 && badges(c.p) > 0 {
			c.remind = true
		}
		travel := m.Result != nil && m.Result.Travel
		if travel {
			c.panel, c.profile, c.notice = "", nil, line{}
		}
		if b := c.p.Battle; b != nil && b.Duel {
			c.duelUntil = c.now.Add(time.Duration(b.RemainingMS) * time.Millisecond)
		}
		switch {
		case travel || old == nil || old.Pos.Map != c.p.Pos.Map || old.Battle != nil || len(old.Party) == 0:
			c.move.reset(c.p.Pos, c.p.Dir)
		case c.p.Battle != nil:
			if c.move.local.Pos == c.p.Pos {
				c.move.n = 0 // Let the accepted final step finish under the encounter animation.
			} else {
				c.move.corrections++
				c.move.reset(c.p.Pos, c.p.Dir)
			}
		}
		c.awaiting = time.Time{}
		if old == nil || (old.Battle == nil) != (c.p.Battle == nil) {
			c.sub = "moves"
			c.panel = ""
			c.selected = -1
		} else if c.p.Battle != nil && old.Battle.Active != c.p.Battle.Active {
			// A new monster is out, so offer its moves rather than the swap list.
			c.sub = "moves"
		} else if c.p.Battle != nil && c.sub == "tonic" && old.Turn != c.p.Turn {
			// The tonic was used; a refused one leaves the picker open with the reason.
			c.sub = "items"
		}
		if m.Result != nil && m.Result.Duel != nil {
			// The results screen follows the battle's closing animation.
			c.duelResult, c.panel = m.Result.Duel, "duel-result"
		}
		c.preload(c.p)
		idle := len(c.view.steps) == 0
		animate := c.view.plan(old, c.p, m.Result)
		if animate && idle {
			c.input.reset()
			c.notice = line{}
			c.view.arm(c.now, interactHeld())
		} else if r := m.Result; r != nil && !animate {
			// Party and Storage actions taken from a monster's profile leave it open, and an
			// item used from the Bag's picker returns to the Bag.
			switch {
			case c.panel == "use" && r.Panel == "party":
				c.panel = "bag"
			case r.Panel != "" && (c.panel != "monster" || r.Panel != "party"):
				c.panel = r.Panel
			}
			if r.Offer != nil && c.p.Battle == nil {
				c.notice = challengeLine(*r.Offer, c.p.Pos.Map, c.now, interactHeld())
				c.noticeAt, c.noticePage = c.now, 0
				c.input.reset()
			} else if r.Text != "" {
				c.say(r.Speaker, r.Text)
			}
			c.cue(r.Sound)
		}
		c.beginJourney(old)
	case protocol.World:
		if c.p == nil || m.Pos == nil || !knownMap(m.Pos.Map) {
			return
		}
		if m.Reset {
			clear(c.actors)
			c.remoteTick = 0
		}
		if m.Reset || len(m.NPCs) > 0 || c.walk.m != m.Pos.Map {
			c.walk.place(m.Pos.Map, m.NPCs, c.now, m.Reset || c.walk.m != m.Pos.Map)
		}
		if m.Online != 0 {
			c.online = m.Online
		}
		if c.p.Pos != *m.Pos || c.p.Dir != m.Dir || m.Visits != 0 && m.Visits != c.p.Visits {
			old := c.p
			next := *old
			next.Pos, next.Dir = *m.Pos, m.Dir
			if m.Visits != 0 {
				next.Visits = m.Visits
			}
			c.p = &next
			if len(c.view.steps) == 0 && c.view.plan(old, c.p, nil) {
				c.input.reset()
				c.notice = line{}
				if c.panel == "atlas" {
					c.panel = ""
				}
			}
		}
		if m.Move != nil {
			rejected := m.Move.Rejected > c.diag.rejected
			c.diag.ack(*m.Move)
			if rejected {
				c.fx.entry = entry{}
			}
			if c.p.Battle == nil {
				c.move.reconcile(c.here(m.Pos.Map), *m.Pos, m.Dir, *m.Move, c.now, rejected)
			}
		} else if c.move.n == 0 && c.p.Battle == nil && (c.move.local.Pos != *m.Pos || c.move.local.Dir != m.Dir) {
			c.move.reset(*m.Pos, m.Dir)
		}
		if len(m.Nearby)+len(m.Steps) > 0 && m.Tick > c.remoteTick {
			at := c.now.Add(75 * time.Millisecond)
			if c.remoteTick != 0 {
				at = c.remoteAt.Add(time.Duration(m.Tick-c.remoteTick) * 50 * time.Millisecond)
				at = timeClamp(at, c.now, c.now.Add(125*time.Millisecond))
			}
			c.remoteTick, c.remoteAt = m.Tick, at
			for _, a := range m.Nearby {
				c.mergeAvatar(a, at, m.Reset)
			}
			for _, step := range m.Steps {
				if a, ok := c.actors[step.ID]; ok {
					next := a.Avatar
					next.Pos.X, next.Pos.Y, next.Dir = step.X, step.Y, step.Dir
					c.mergeAvatar(next, at, false)
				}
			}
		}
		c.bubbles.moved(m.Pos.Map)
		for _, id := range m.Left {
			c.bubbles.leave(id)
			if a, ok := c.actors[id]; ok {
				// Someone leaving from beside a door is seen walking in through it.
				c.fx.depart(id, a, c.now)
			}
			delete(c.actors, id)
		}
	case protocol.Emote:
		if e := m.NPCEmote; e != nil && c.p != nil && e.Emote >= 0 && e.Emote < len(game.Emotes) && e.Map == c.p.Pos.Map {
			c.bubbles.show(npcBubble(int(e.Rider)), e.Emote, e.Map, c.now)
		}
		e := m.Emote
		if c.p == nil || e == nil || e.Emote < 0 || e.Emote >= len(game.Emotes) {
			return
		}
		if e.Rider == c.p.ID {
			c.awaiting = time.Time{}
		}
		if e.Map == c.p.Pos.Map {
			c.bubbles.show(e.Rider, e.Emote, e.Map, c.now)
		}
	case protocol.Error:
		c.awaiting = time.Time{}
		c.say(m.Speaker, m.Error)
		c.refused(m.Speaker)
	case protocol.Invite:
		c.awaiting = time.Time{}
		c.invite = m.Challenge
		if c.invite != nil {
			c.inviteUntil = c.now.Add(time.Duration(c.invite.RemainingMS) * time.Millisecond)
			c.panel = ""
		}
		if m.Error != "" {
			c.say("", m.Error)
			c.cue("error")
		}
		c.closeAtlas()
	case protocol.Trade:
		c.awaiting = time.Time{}
		c.tradeUpdate(m.Trade, m.Error)
	case protocol.OnlineList:
		c.awaiting = time.Time{}
		c.notice = line{}
		c.directory = nil
		c.streakOpen, c.streakNoticeAt = false, time.Time{}
		if c.panel != "online" {
			c.onlineFrom = mainOr(c.panel)
		}
		c.riders, c.panel, c.page = m.Riders, "online", 0
	case protocol.PlayerDirectory:
		c.awaiting = time.Time{}
		if c.panel == "online" && m.Directory != nil {
			c.notice, c.directory = line{}, m.Directory
		}
	case protocol.Interaction:
		c.awaiting = time.Time{}
		c.notice = line{}
		c.riderFrom = mainOr(c.panel)
		c.profile, c.panel = m.Profile, "rider"
	case protocol.TrainerProfile:
		c.awaiting = time.Time{}
		// A rider's own profile opens from the top bar or Settings, wherever they asked from.
		own := m.Profile != nil && c.p != nil && m.Profile.ID == c.p.ID
		if c.asking != c.panel {
			return
		}
		switch {
		case c.panel == "online" || c.panel == "rider":
			c.profileFrom = c.panel
		case own && c.panel == "settings":
			c.profileFrom = "settings"
		case own:
			// Like the online count, Back leads to Menu if it was open, or else to the map.
			c.profileFrom = mainOr(c.panel)
		default:
			return
		}
		c.notice = line{}
		c.profile, c.panel = m.Profile, "profile"
	case protocol.BattleRecord, protocol.DuelHistory, protocol.DuelDetail:
		c.awaiting = time.Time{}
		// A reply only opens its screen if the rider is still where they asked from.
		if c.asking != c.panel {
			return
		}
		c.notice = line{}
		switch {
		case m.Records != nil:
			c.records, c.panel = m.Records, "record"
		case m.History != nil:
			if c.panel != "history" {
				c.historyFrom = c.panel
			}
			c.history, c.panel = m.History, "history"
		case m.Detail != nil:
			c.detail, c.panel, c.selected = m.Detail, "duel", -1
		}
	case protocol.ProbeReply:
		c.diag.reply(m.ProbeID, c.now)
	}
}

// mainOr is where Back leads from the directory or a nearby rider (onlineFrom and
// riderFrom) opened from panel: the main menu if they were opened from it.
func mainOr(panel string) string {
	if panel == "main" {
		return "main"
	}
	return ""
}

func (c *client) Update() error {
	c.now = time.Now()
	for len(c.network) > 0 {
		e := <-c.network
		if s := e.status; s != nil {
			c.wire, c.connection, c.connectionDetail = s.wire, s.message, s.detail
			if s.wire != nil {
				c.discord, c.guest = s.discord, s.guest
			}
			c.awaiting = time.Time{}
			c.move = movement{corrections: c.move.corrections}
			c.diag.reconnect()
			c.invite = nil
			c.tradeUpdate(nil, "")
			c.online, c.remoteTick, c.riders, c.profile = 0, 0, nil, nil
			c.directory = nil
			c.input.reset()
			clear(c.actors)
			clear(c.bubbles)
			c.emoting = false
			c.walk = walkers{m: -1}
			c.p = nil
			// Battle messages still to be read, such as a victory's rewards, outlast a
			// dropped connection: the server sends no result twice.
			if !c.view.pending() {
				c.view.reset(nil)
			}
			c.panel = ""
			c.notice = line{}
		} else {
			c.message(e.message)
		}
	}
	// Remote riders' queued steps fall due whether or not another message has arrived.
	if p := c.view.shown; p != nil {
		c.fx.show(p.Pos.Map, game.World[p.Pos.Map])
	}
	for id, a := range c.actors {
		if a.advance(c.now, &c.fx) {
			c.actors[id] = a
		}
	}
	c.fx.advance(c.now)
	c.bubbles.expire(c.now)
	for len(c.results) > 0 {
		c.loaded(<-c.results)
	}
	c.preload(c.p)
	c.refreshAtlas()
	c.prefetchSounds()
	c.advance(false)
	if !c.awaiting.IsZero() && c.now.After(c.awaiting) {
		c.awaiting = time.Time{}
		c.say("", "No reply. Try again.")
		c.cue("error")
	}
	c.relayout()
	c.updateInput()
	if c.p != nil && c.notice.walkedAway(c.move.local.Pos) {
		c.notice = line{}
	}
	c.remindToLink()
	c.updateDiagnostics()
	c.snapshot()
	return nil
}

// say shows text in the dialogue box, said by speaker (empty for system messages), until
// another line replaces it or the rider walks off the tile they heard it on.
func (c *client) say(speaker, text string) {
	c.notice, c.noticeAt, c.noticePage = line{speaker: speaker, text: text, place: -1}, c.now, 0
	if c.p != nil {
		c.notice.place, c.notice.at = c.p.Pos.Map, c.move.local.Pos
	}
}

// said is the dialogue line to show now.
func (c *client) said() line {
	if c.p == nil {
		return c.notice
	}
	return c.notice.on(c.p.Pos.Map)
}

// refused sounds a turned-down action: an error, or an NPC's reply like any other line.
func (c *client) refused(speaker string) {
	if speaker != "" {
		c.cue("select")
	} else {
		c.cue("error")
	}
}

// prefetchSounds fetches the common cues once a gesture has unlocked audio, and a battle's
// move sounds as it starts, so its first strike needn't wait for one.
func (c *client) prefetchSounds() {
	if !c.unlocked || c.snd.silent() {
		return
	}
	if !c.soundPrefetched {
		c.soundPrefetched = true
		c.prefetch(commonCues)
	}
	if c.p == nil || c.p.Battle == c.battleSounds {
		return
	}
	c.battleSounds = c.p.Battle
	if b := c.p.Battle; b != nil {
		var moves []int
		for _, m := range append(slices.Clone(c.p.Party), b.Foes...) {
			moves = append(moves, m.Moves()...)
		}
		c.prefetch(moveSounds(moves))
	}
}

func (c *client) prefetch(names []string) {
	if c.audio.Truthy() {
		c.audio.Call("prefetch", strings.Join(names, ","))
	}
}

// cue plays a sound effect once the first gesture has unlocked audio, unless sound is off.
func (c *client) cue(name string) {
	if name == "" || !c.unlocked || c.snd.silent() {
		return
	}
	c.sfxLog.requested(name)
	if c.audio.Truthy() {
		c.audio.Call("play", name, jingles[name])
	}
}

// setSound saves new sound preferences and applies them to the cues playing.
func (c *client) setSound(p soundPrefs) {
	c.snd = p
	volume, sound := p.saved()
	storage("setItem", volumeKey, volume)
	storage("setItem", soundKey, sound)
	if c.audio.Truthy() {
		c.audio.Call("setGain", p.gain())
	}
}

func (c *client) advance(skip bool) {
	s, ok := c.view.current()
	if !ok {
		return
	}
	if c.view.start.IsZero() {
		if s.show != nil && !c.ready(s.show) {
			return
		}
		if s.kind == fadeOut && c.fx.holdFade(c.now) && !skip {
			return // let the door the rider walks into open first
		}
		before := c.view.shown
		c.view.apply(s)
		if p := s.show; s.kind == fadeIn && p != nil && before != nil && before.Pos.Map != p.Pos.Map {
			c.arrived(before.Pos.Map, p)
		}
		c.view.start, c.view.pageAt = c.now, c.now
		c.view.duration = s.duration
		if c.fast {
			c.view.duration /= 2
		}
		c.view.damaged = false
		c.cue(s.cue)
	}
	k := c.view.progress(c.now)
	if !c.view.damaged {
		if cues := s.soundAt(k, c.view.monsters); len(cues) > 0 {
			for _, cue := range cues {
				c.cue(cue)
			}
			c.view.damaged = true
		}
	}
	if !s.reads() {
		if k == 1 || skip {
			c.endStep()
		}
		return
	}
	// A battle message, once animated and typed out, reads on by itself after a routine
	// message's reading time, or waits for Continue on an outcome. One press reads one page,
	// and only once the press that came before it has been let go. A message that reads on
	// by itself gives the next the longer prompt arming and forgets Continue presses still
	// down, so a press meant for it can't skip an outcome that replaces it.
	pages, waiting := c.reading()
	if !waiting {
		return
	}
	ready := c.view.settle(c.now)
	if skip && !c.view.armed(c.now) || !skip && !due(ready, c.now, c.readWait(s, pages[c.view.page])) {
		return
	}
	arming := readArming
	if !skip {
		arming = promptArming
		c.input.dropContinue()
	}
	if c.view.turn(c.now, len(pages), interactHeld(), arming) {
		c.endStep()
	}
}

func (c *client) endStep() {
	c.view.finish()
	if len(c.view.steps) == 0 {
		c.view.show(c.p)
		for id, a := range c.actors {
			if c.p == nil || a.Pos.Map != c.p.Pos.Map {
				delete(c.actors, id)
			}
		}
	}
}

// readWait is how long a fully shown page of s's text waits before reading on by itself:
// a routine message's reading time, for Continue on an outcome (any time with the auto
// battle-text setting), or briefly when a duel turn is close to timing out, so the rider
// gets back to the moves before it does.
func (c *client) readWait(s step, text string) time.Duration {
	if c.duelRush() {
		return rushWait
	}
	return s.wait(text, c.autoRead, c.fast)
}

// duelRushSeconds is the duel turn time left below which battle messages read on by
// themselves. The server's turn timer stays the authority.
const duelRushSeconds = 10

func (c *client) duelRush() bool {
	if c.p == nil || c.p.Battle == nil {
		return false
	}
	b := c.p.Battle
	return b.Duel && !b.Waiting && !b.OpponentAway && secondsLeft(c.now, c.duelUntil) <= duelRushSeconds
}

func badges(p *game.Player) int {
	n := 0
	for _, earned := range p.Badges {
		if earned {
			n++
		}
	}
	return n
}

// remindToLink suggests linking Discord once, when the overworld is idle after a guest's
// first badge. It is never stored: a rider earns a first badge only once.
func (c *client) remindToLink() {
	if !c.remind || !c.guest || c.p == nil || c.p.Battle != nil || len(c.view.steps) > 0 || c.panel != "" || c.invite != nil || c.said().text != "" {
		return
	}
	c.remind = false
	c.notice = linkReminder(c.p.Pos.Map, c.now, interactHeld())
	c.noticeAt, c.noticePage = c.now, 0
	c.input.reset()
}
