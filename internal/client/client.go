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
	"io"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall/js"
	"time"

	"github.com/coder/websocket"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/audio"
	"github.com/hajimehoshi/ebiten/v2/audio/wav"
	"github.com/vmihailenco/msgpack/v5"
	"lowtide/internal/game"
	"lowtide/internal/protocol"
	"lowtide/internal/scenery"
)

var origin = js.Global().Get("location").Get("origin").String()

type asset struct {
	key  string
	data any
	err  error
}

type status struct {
	wire    *websocket.Conn
	message string
	detail  string
	discord string
}

type networkEvent struct {
	status  *status
	message protocol.Message
}

type client struct {
	p                           *game.Player
	view                        presentation
	invite                      *protocol.Challenge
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
	wire                        *websocket.Conn
	network                     chan networkEvent
	resume                      chan struct{}
	out                         chan protocol.Intent
	awaiting, noticeAt          time.Time
	panel, sub                  string
	notice                      line
	tooltip                     tooltip
	// tapped is the battle card whose type emblem was last tapped, named until tappedUntil.
	tapped                        int
	tappedUntil                   time.Time
	emblems                       [len(game.Elements)]*ebiten.Image
	connection, connectionDetail  string
	discord                       string
	nicknameFeedback              string
	nicknameVisible, linksVisible bool
	page, selected                int
	// rosterPages is how many pages Party or Storage took when last drawn, and rosterWheel
	// the mouse wheel's travel toward the next page, so the wheel and Page Up/Down can page.
	rosterPages    int
	rosterWheel    float64
	noticePage     int
	unlocked, fast bool
	snd            soundPrefs
	// autoRead reads battle messages on by themselves instead of waiting for Continue.
	autoRead         bool
	soundPrefetched  bool
	signingOut       atomic.Bool
	maps             map[int]game.Map
	atlas            atlasView
	images           map[string]*ebiten.Image
	pending          map[string]time.Time
	sounds           map[string][]byte
	results          chan asset
	audio            *audio.Context
	queued           []queuedCue
	voices           []playingCue
	sfxLog           soundLog
	frame, world, ui *ebiten.Image
	scenes           map[int]*scene
	actors           map[int64]remoteActor
	fx               effects
	seen             fxSeen
	flake            *ebiten.Image
	flakeOp          ebiten.DrawImageOptions
	move             movement
	diag             diagnostics
	sprites          map[spriteSource]*ebiten.Image
	objects          []scenery.Sprite
	tags             []tag
	layout           layout
	input            controls
	now              time.Time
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
		maps: make(map[int]game.Map), images: make(map[string]*ebiten.Image), pending: make(map[string]time.Time), sounds: make(map[string][]byte),
		results: make(chan asset, 16), audio: audio.NewContext(22050), actors: make(map[int64]remoteActor), scenes: make(map[int]*scene),
	}
	doc := js.Global().Get("document")
	canvas := doc.Call("querySelector", "canvas")
	viewports := doc.Call("querySelectorAll", `meta[name="viewport"]`)
	for i := 0; i < viewports.Get("length").Int(); i++ {
		viewports.Index(i).Set("content", "width=device-width, initial-scale=1")
	}
	c.revision = doc.Call("querySelector", `meta[name="assets-version"]`).Get("content").String()
	c.bindBrowser(doc, canvas)
	c.loadPreferences()
	c.bindFXDebug()
	c.bindDialogueDebug()
	c.bindPanelDebug()
	c.bindSoundDebug()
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
		raw, err := fetch("/auth/session", "GET", 200)
		if errors.Is(err, errSignedOut) {
			c.network <- networkEvent{status: &status{nil, "Signing in", "Your session ended. Returning to sign-in…", ""}}
			signIn()
			return
		}
		var account struct{ Discord string }
		if err == nil {
			err = json.Unmarshal(raw, &account)
		}
		var wire *websocket.Conn
		if err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			wire, _, err = websocket.Dial(ctx, "ws"+strings.TrimPrefix(origin, "http")+"/play", nil)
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
			c.network <- networkEvent{status: &status{wire, "Online", "", account.Discord}}
			began := time.Now()
			err = c.connected(wire)
			wire.CloseNow()
			pace.lasted(time.Since(began))
			if errors.Is(err, errReplaced) {
				// Reconnecting automatically would take the rider back from the newer tab or device.
				select {
				case <-c.resume:
				default:
				}
				c.network <- networkEvent{status: &status{nil, "Paused", "Lowtide was opened in another tab or on another device.", ""}}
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
		c.network <- networkEvent{status: &status{nil, "Reconnecting", detail, ""}}
		time.Sleep(wait)
	}
}

var (
	errReplaced = errors.New("rider opened elsewhere")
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
		first = false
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
	if c.images[key] != nil || c.sounds[key] != nil {
		return
	}
	c.pending[key] = time.Time{}
	go func() {
		name := c.assetPath(key)
		if strings.HasPrefix(key, "maps/") {
			name = "/" + key
		}
		raw, err := fetch(name, "GET", 200)
		r := asset{key: key, err: err}
		if err == nil {
			if key == "maps/atlas" {
				var atlas game.Atlas
				r.err = json.Unmarshal(raw, &atlas)
				r.data = atlas
			} else if strings.HasPrefix(key, "maps/") {
				var m game.Map
				r.err = json.Unmarshal(raw, &m)
				r.data = m
			} else if strings.HasSuffix(key, ".png") {
				r.data, _, r.err = image.Decode(bytes.NewReader(raw))
			} else {
				w, e := wav.DecodeWithoutResampling(bytes.NewReader(raw))
				r.err = e
				if e == nil {
					r.data, r.err = io.ReadAll(w)
				}
			}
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
	switch data := a.data.(type) {
	case image.Image:
		c.images[a.key] = ebiten.NewImageFromImage(data)
		c.diag.textures++
	case []byte:
		c.sounds[a.key] = data
	case game.Map:
		i, _ := strconv.Atoi(strings.TrimPrefix(a.key, "maps/"))
		c.maps[i] = data
	case game.Atlas:
		c.atlas.data = &data
	}
}

func (c *client) preload(p *game.Player) {
	if p == nil {
		return
	}
	if _, ok := c.maps[p.Pos.Map]; !ok {
		c.load(fmt.Sprintf("maps/%d", p.Pos.Map))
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
		(c.p.Battle != nil || c.invite != nil || c.npcDialogueActive()) {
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
		world, ok := c.maps[c.p.Pos.Map]
		if !ok {
			return
		}
		dest, ok = c.move.candidate(world, arg, now)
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
		if m.Player == nil {
			return
		}
		old := c.p
		c.p = m.Player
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
			if r.Panel != "" {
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
	case protocol.World:
		if c.p == nil || m.Pos == nil {
			return
		}
		if m.Reset {
			clear(c.actors)
			c.remoteTick = 0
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
				c.move.reconcile(c.maps[m.Pos.Map], *m.Pos, m.Dir, *m.Move, c.now, rejected)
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
		for _, id := range m.Left {
			if a, ok := c.actors[id]; ok {
				// Someone leaving from beside a door is seen walking in through it.
				c.fx.depart(id, a, c.now)
			}
			delete(c.actors, id)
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
		// A rider's own profile opens from the top bar or Menu, wherever they asked from.
		own := m.Profile != nil && c.p != nil && m.Profile.ID == c.p.ID
		if c.asking != c.panel {
			return
		}
		switch {
		case c.panel == "online" || c.panel == "rider":
			c.profileFrom = c.panel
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
			if s.discord != "" {
				c.discord = s.discord
			}
			c.awaiting = time.Time{}
			c.move = movement{corrections: c.move.corrections}
			c.diag.reconnect()
			c.invite = nil
			c.online, c.remoteTick, c.riders, c.profile = 0, 0, nil, nil
			c.directory = nil
			c.input.reset()
			clear(c.actors)
			c.p = nil
			// Battle messages still to be read, such as a victory's rewards, outlast a
			// dropped connection: the server sends no result twice.
			if !c.view.pending() {
				c.view.reset(nil)
			}
			c.panel = ""
			c.queued = nil
			c.notice = line{}
		} else {
			c.message(e.message)
		}
	}
	// Remote riders' queued steps fall due whether or not another message has arrived.
	if p := c.view.shown; p != nil {
		if m, ok := c.maps[p.Pos.Map]; ok {
			c.fx.show(p.Pos.Map, m)
		}
	}
	for id, a := range c.actors {
		if a.advance(c.now, &c.fx) {
			c.actors[id] = a
		}
	}
	c.fx.advance(c.now)
	for len(c.results) > 0 {
		c.loaded(<-c.results)
	}
	c.preload(c.p)
	c.refreshAtlas()
	if c.unlocked && !c.snd.silent() && !c.soundPrefetched {
		c.soundPrefetched = true
		for _, name := range cueNames {
			c.load(name + ".wav")
		}
	}
	c.advance(false)
	c.playCues()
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
	c.updateDiagnostics()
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

// queuedCue is a sound effect waiting for its WAV to load or for audio to be ready.
type queuedCue struct {
	name string
	at   time.Time
}

// playingCue is a sound effect's player, kept until it is stopped or replaced.
type playingCue struct {
	name   string
	player *audio.Player
}

// cueLate is how long a cue may wait to load before it is dropped as no longer timely.
const cueLate = 1500 * time.Millisecond

// cue plays a sound effect once the first gesture has unlocked audio, unless sound is off.
func (c *client) cue(name string) {
	if name == "" || !c.unlocked || c.snd.silent() {
		return
	}
	c.sfxLog.requested(name)
	for _, q := range c.queued {
		if q.name == name {
			return
		}
	}
	if len(c.queued) < maxVoices {
		c.queued = append(c.queued, queuedCue{name, c.now})
		c.load(name + ".wav")
	}
}

// playCues starts the queued cues whose sounds have loaded and drops those waiting too long.
func (c *client) playCues() {
	ready := c.audio.IsReady()
	kept := c.queued[:0]
	for _, q := range c.queued {
		if pcm := c.sounds[q.name+".wav"]; ready && len(pcm) > 0 {
			c.play(q.name, pcm)
		} else if c.now.Sub(q.at) < cueLate {
			kept = append(kept, q)
			c.load(q.name + ".wav")
		}
	}
	c.queued = kept
}

// play starts a cue, first stopping the voices evict picks so at most maxVoices sound.
func (c *client) play(name string, pcm []byte) {
	voices := make([]voice, len(c.voices))
	for i, v := range c.voices {
		voices[i] = voice{v.name, v.player.IsPlaying()}
	}
	stop := evict(voices, name)
	for i := len(stop) - 1; i >= 0; i-- {
		c.voices[stop[i]].player.Close()
		c.voices = slices.Delete(c.voices, stop[i], stop[i]+1)
	}
	p := c.audio.NewPlayerFromBytes(pcm)
	p.SetVolume(c.snd.gain())
	p.Play()
	c.voices = append(c.voices, playingCue{name, p})
	c.sfxLog.played(name)
}

// setSound saves new sound preferences and applies them to the cues playing.
func (c *client) setSound(p soundPrefs) {
	c.snd = p
	volume, sound := p.saved()
	storage("setItem", volumeKey, volume)
	storage("setItem", soundKey, sound)
	if p.silent() {
		for _, v := range c.voices {
			v.player.Close()
		}
		c.voices, c.queued = nil, nil
		return
	}
	for _, v := range c.voices {
		v.player.SetVolume(p.gain())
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
		if cue := s.soundAt(k, c.view.monsters); cue != "" {
			c.cue(cue)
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
