//go:build js && wasm

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	_ "image/png"
	"io"
	"strconv"
	"strings"
	"syscall/js"
	"time"

	"github.com/coder/websocket"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/audio"
	"github.com/hajimehoshi/ebiten/v2/audio/wav"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/vmihailenco/msgpack/v5"
	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

var origin = js.Global().Get("location").Get("origin").String()

const (
	sceneW = 240
	sceneH = 160
)

type asset struct {
	key  string
	data any
	err  error
}

type status struct {
	wire    *websocket.Conn
	message string
}

type client struct {
	doc                                           js.Value
	p                                             *game.Player
	invite                                        *protocol.Avatar
	revision                                      string
	wire                                          *websocket.Conn
	statuses                                      chan status
	messages                                      chan protocol.Message
	out                                           chan protocol.Intent
	pauseUntil, movedAt, noticeUntil, effectUntil time.Time
	notice, panel, sub, sound, areaName           string
	selected                                      int
	pointer                                       int
	lastPointer                                   time.Time
	dirButton                                     js.Value
	muted, unlocked                               bool
	maps                                          map[int]game.Map
	images                                        map[string]*ebiten.Image
	pending                                       map[string]time.Time
	sounds                                        map[string][]byte
	results                                       chan asset
	audio                                         *audio.Context
	playing                                       *audio.Player
	frame                                         *ebiten.Image
	actors                                        map[int64]actor
}

func Run() error {
	c := &client{
		doc: js.Global().Get("document"), selected: -1, pointer: -1, statuses: make(chan status, 4),
		messages: make(chan protocol.Message, 32), out: make(chan protocol.Intent, 8),
		maps: make(map[int]game.Map), images: make(map[string]*ebiten.Image), pending: make(map[string]time.Time), sounds: make(map[string][]byte),
		results: make(chan asset, 16), audio: audio.NewContext(22050), actors: make(map[int64]actor),
	}
	canvas := c.doc.Call("querySelector", "canvas")
	viewports := c.doc.Call("querySelectorAll", `meta[name="viewport"]`)
	for i := 0; i < viewports.Get("length").Int(); i++ {
		viewports.Index(i).Set("content", "width=device-width, initial-scale=1, viewport-fit=cover")
	}
	c.revision = c.doc.Call("querySelector", `meta[name="assets-version"]`).Get("content").String()
	c.doc.Get("documentElement").Get("style").Call("setProperty", "--details", fmt.Sprintf(`url("%s")`, c.assetPath("details.png")))
	canvas.Call("setAttribute", "aria-hidden", "true")
	canvas.Call("setAttribute", "tabindex", "-1")
	viewport := c.element("viewport")
	// Focus the game scene, not the page chrome, for desktop movement.
	c.on(viewport, "click", func(e js.Value) {
		if !e.Get("target").Call("closest", "button").Truthy() {
			canvas.Call("focus")
		}
	})
	c.canvasEvents(canvas)
	c.bind()
	c.load("tiles.png")
	c.load("people.png")
	go c.connect()
	ebiten.SetRunnableOnUnfocused(false)
	ebiten.SetTPS(30)
	return ebiten.RunGame(c)
}

func (c *client) connect() {
	wait := 300 * time.Millisecond
	for {
		_, err := fetch("/session", "POST", 204)
		var wire *websocket.Conn
		if err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			wire, _, err = websocket.Dial(ctx, "ws"+strings.TrimPrefix(origin, "http")+"/play", nil)
			cancel()
		}
		if err == nil {
			wire.SetReadLimit(128 << 10)
			for len(c.out) > 0 {
				<-c.out
			}
			c.statuses <- status{wire, "Online"}
			err = c.connected(wire)
			wire.CloseNow()
			wait = 300 * time.Millisecond
		}
		js.Global().Get("console").Call("warn", "Lowtide connection: "+err.Error())
		c.statuses <- status{nil, "Reconnecting…"}
		time.Sleep(wait)
		wait = min(4*time.Second, wait*2)
	}
}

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
			}
		}
	}()
	for {
		typ, raw, err := wire.Read(ctx)
		if err != nil {
			return err
		}
		var m protocol.Message
		if typ != websocket.MessageBinary {
			return fmt.Errorf("unexpected non-binary message")
		}
		if err = msgpack.Unmarshal(raw, &m); err != nil {
			return err
		}
		select {
		case c.messages <- m:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (c *client) assetPath(key string) string { return "/assets/" + key + "?v=" + c.revision }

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
			if strings.HasPrefix(key, "maps/") {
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
	case []byte:
		c.sounds[a.key] = data
	case game.Map:
		i, _ := strconv.Atoi(strings.TrimPrefix(a.key, "maps/"))
		c.maps[i] = data
		if c.p != nil && c.p.Pos.Map == i {
			c.area()
		}
	}
}

func (c *client) area() {
	if c.p == nil {
		return
	}
	m, ok := c.maps[c.p.Pos.Map]
	if !ok {
		c.load(fmt.Sprintf("maps/%d", c.p.Pos.Map))
		c.areaName = ""
		return
	}
	if m.Name != c.areaName {
		el := c.element("location")
		el.Set("textContent", m.Name+" · "+m.Subtitle)
		c.areaName = m.Name
		c.element("summary").Set("textContent", m.Name)
	}
}

func (c *client) send(op, arg int) {
	now := time.Now()
	if c.wire == nil || c.p == nil {
		c.say("Waiting for the server…")
		return
	}
	if op == game.ActMove {
		if c.p.Battle != nil || c.panel != "" || len(c.p.Party) == 0 || now.Sub(c.movedAt) < 155*time.Millisecond {
			return
		}
		c.movedAt = now
	} else {
		if now.Before(c.pauseUntil) {
			return
		}
		c.pauseUntil = now.Add(130 * time.Millisecond)
	}
	select {
	case c.out <- protocol.Intent{Op: op, Arg: arg, Turn: c.p.Turn}:
	default:
		c.say("Connection busy. Try again.")
	}
}

func (c *client) message(m protocol.Message) {
	switch m.Kind {
	case protocol.State:
		if m.Player == nil {
			return
		}
		entering := len(m.Player.Party) > 0 && (c.p == nil || len(c.p.Party) == 0)
		if c.p == nil || c.p.Pos.Map != m.Player.Pos.Map {
			clear(c.actors)
		}
		if m.Player.Battle == nil || c.p == nil || c.p.Battle == nil {
			c.sub = "moves"
		}
		c.p = m.Player
		if c.p.Battle != nil {
			c.panel = ""
			c.clearPointer()
		}
		if r := m.Result; r != nil {
			if r.Panel != "" {
				c.panel = r.Panel
			}
			if r.Text != "" {
				c.say(r.Text)
			}
			if r.Sound != "" && c.unlocked && !c.muted {
				c.sound = r.Sound
				c.load(r.Sound + ".wav")
			}
			if r.Sound == "attack" || r.Sound == "damage" {
				c.effectUntil = time.Now().Add(200 * time.Millisecond)
			}
		}
		c.area()
		c.renderUI()
		if entering {
			c.doc.Call("querySelector", "canvas").Call("focus")
		}
	case protocol.World:
		if c.p == nil || m.Pos == nil {
			return
		}
		if m.Reset || c.p.Pos.Map != m.Pos.Map {
			clear(c.actors)
		}
		c.p.Pos, c.p.Dir = *m.Pos, m.Dir
		now := time.Now()
		for _, a := range m.Nearby {
			c.mergeAvatar(a, now)
		}
		c.mergeAvatar(protocol.Avatar{ID: c.p.ID, Name: c.p.Name, Pos: c.p.Pos, Dir: c.p.Dir}, now)
		for _, id := range m.Left {
			delete(c.actors, id)
		}
		c.area()
	case protocol.Error:
		c.say(m.Error)
	case protocol.Invite:
		c.invite = m.From
		c.renderInvite()
	}
}

func (c *client) Update() error {
	for len(c.statuses) > 0 {
		s := <-c.statuses
		c.wire = s.wire
		c.element("connection").Set("textContent", s.message)
		if s.wire == nil {
			c.clearPointer()
			if c.p == nil && c.element("boot-status").Truthy() {
				c.element("boot-status").Set("textContent", s.message)
			} else {
				c.say(s.message)
			}
		}
	}
	for len(c.messages) > 0 {
		c.message(<-c.messages)
	}
	for len(c.results) > 0 {
		c.loaded(<-c.results)
	}
	c.area()
	c.load("tiles.png")
	c.load("people.png")
	if c.sound != "" && c.audio.IsReady() {
		if pcm := c.sounds[c.sound+".wav"]; len(pcm) > 0 {
			if c.playing != nil {
				c.playing.Close()
			}
			c.playing = c.audio.NewPlayerFromBytes(pcm)
			c.playing.SetVolume(.6)
			c.playing.Play()
			c.sound = ""
		} else {
			c.load(c.sound + ".wav")
		}
	}
	if c.pointer >= 0 && time.Since(c.lastPointer) < 12*time.Second && c.selected >= 0 {
		c.send(game.ActMove, c.selected)
	}
	for dir, keys := range [4][2]ebiten.Key{{ebiten.KeyArrowDown, ebiten.KeyS}, {ebiten.KeyArrowLeft, ebiten.KeyA}, {ebiten.KeyArrowRight, ebiten.KeyD}, {ebiten.KeyArrowUp, ebiten.KeyW}} {
		if ebiten.IsKeyPressed(keys[0]) || ebiten.IsKeyPressed(keys[1]) {
			c.send(game.ActMove, dir)
			break
		}
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyE) {
		c.ui("talk")
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyP) {
		c.ui("party")
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyB) {
		c.ui("bag")
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
		c.ui("close")
	}
	if !c.noticeUntil.IsZero() && time.Now().After(c.noticeUntil) {
		c.noticeUntil = time.Time{}
		c.element("notice").Set("textContent", "Explore the tall grass or talk to someone nearby.")
	}
	return nil
}

func (c *client) Layout(w, h int) (int, int) { return max(1, w), max(1, h) }
