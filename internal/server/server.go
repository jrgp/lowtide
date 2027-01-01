package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/VictoriaMetrics/metrics"
	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"
	"github.com/vmihailenco/msgpack/v5"
	"golang.org/x/oauth2"
	"golang.org/x/time/rate"
	"lowtide/internal/game"
	"lowtide/internal/protocol"
	"lowtide/internal/storage"
)

const (
	tickInterval = 50 * time.Millisecond
	maxPeers     = 128
	cookieName   = "lowtide_session"
)

type peer struct {
	p           game.Player
	ip          string // The client address resolved when the connection opened.
	guest       bool   // The rider had no Discord account when the connection opened.
	session     []byte
	expires     time.Time
	cancel      context.CancelFunc
	ws          *websocket.Conn
	done        chan struct{}
	in          chan request
	out         chan []byte
	head        request
	nextStep    int64
	move        protocol.MoveAck
	moveChanged bool
	// saved is the rider's state as last saved; saves write only what differs from it.
	saved           game.Player
	dirty           bool // The rider walked since their position was last saved.
	seen            bool
	pos             game.Pos
	dir             int
	nearby          []protocol.Avatar
	visits          uint64
	game            *match
	invite          *invitation
	trade           *trade
	nextInvite      time.Time
	inviteAfter     time.Time
	nextInteraction time.Time
	nextRoster      time.Time
	nextDirectory   time.Time
	nextRecords     time.Time
	nextNickname    time.Time
	onlineCount     int
	streakReset     int64
	closing         bool
	run             *battleRun // The rider's wild or trainer battle, counted in Server.battles.
}

type Server struct {
	db     *storage.DB
	static http.Handler
	// landing maps the sign-in page's image files to their versioned URLs.
	landing map[string]string
	build   string
	origin  string
	secure  bool
	oauth   oauth2.Config
	// userURL is Discord's /users/@me; client bounds Discord requests.
	userURL   string
	client    *http.Client
	mu        sync.Mutex
	peers     map[int64]*peer
	duels     map[int64]*match
	nextMatch int
	closed    bool
	authMu    sync.Mutex
	attempts  map[string]attempt
	choices   map[string]choice
	limits    map[string]*rate.Limiter
	// authRate limits sign-in requests per address, with a burst of 10.
	authRate rate.Limit
	// guestRate limits creating guests per address, with a burst of guestBurst, and
	// guestLimit limits creating them overall.
	guestLimits map[string]*rate.Limiter
	guestRate   rate.Limit
	guestLimit  *rate.Limiter
	// maintenance runs the expiry of inactive guests outside the simulation.
	maintenance    sync.WaitGroup
	cleaning       atomic.Bool
	trustedProxies []netip.Prefix
	pvpXP          float64
	streak         game.StreakRules
	log            *slog.Logger
	metrics        *metrics.Set
	// present holds the riders counted in connected; a replaced connection hands its
	// rider over to the newer one.
	present   map[int64]struct{}
	connected atomic.Int64
	// connectedGuests counts the connected riders that are guests.
	connectedGuests atomic.Int64
	battles         atomic.Int64 // Wild and trainer battles of connected riders, plus duels.
	npcBattles      atomic.Int64 // The wild and trainer battles in battles.
	// crowd is where the patrolling trainers stand; the simulation alone moves them.
	crowd *game.Crowd
	// walkers and walked are replicate's reusable buffers for NPC positions.
	walkers []game.NPCStep
	walked  []protocol.AvatarStep
}

const (
	guestBurst = 5
	// guestLifetime is how long a guest can go without playing before it is deleted.
	guestLifetime = 30 * 24 * time.Hour
)

// New expects a Config validated by ConfigFromEnv or built by tests.
func New(db *storage.DB, static http.Handler, c Config) *Server {
	userURL := c.UserURL
	if userURL == "" {
		userURL = "https://discord.com/api/users/@me"
	}
	if c.Streak == (game.StreakRules{}) {
		c.Streak = defaultStreakRules()
	}
	if c.Logger == nil {
		c.Logger = slog.Default()
	}
	s := &Server{db: db, static: static, landing: c.Landing, build: c.ClientBuild, origin: c.PublicURL, secure: strings.HasPrefix(c.PublicURL, "https://"),
		oauth: newOAuth(c), userURL: userURL, client: &http.Client{Timeout: 10 * time.Second},
		peers: make(map[int64]*peer), duels: make(map[int64]*match), attempts: make(map[string]attempt), choices: make(map[string]choice), limits: make(map[string]*rate.Limiter), authRate: rate.Every(3 * time.Second),
		guestLimits: make(map[string]*rate.Limiter), guestRate: rate.Every(30 * time.Second), guestLimit: rate.NewLimiter(rate.Every(3*time.Second), 30), trustedProxies: c.TrustedProxies, pvpXP: c.PvPXPMultiplier, streak: c.Streak,
		log: c.Logger, present: make(map[int64]struct{}), crowd: game.NewCrowd(time.Now())}
	s.metrics = s.newMetrics()
	return s
}

func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(s.resolveClient)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Referrer-Policy", "same-origin")
			w.Header().Set("X-Frame-Options", "DENY")
			next.ServeHTTP(w, r)
		})
	})
	// Public pages and files answer HEAD as well as GET, for link previews and checkers.
	get := func(pattern string, h http.HandlerFunc) {
		r.Get(pattern, h)
		r.Head(pattern, h)
	}
	get("/", s.home)
	r.Get("/auth/discord/login", s.discordLogin)
	r.Get("/auth/discord/callback", s.discordCallback)
	r.Post("/auth/discord/choose", s.choose)
	r.Post("/auth/guest", s.playAsGuest)
	r.Post("/auth/logout", s.logout)
	r.Get("/metrics", s.serveMetrics)
	if s.static != nil {
		// The sign-in page's fonts, icons, artwork and screenshots, the artwork credits and the player guide with its
		// screenshots, monster sprites and type emblems are the only game files served before
		// signing in.
		get("/fonts/*", s.static.ServeHTTP)
		get("/landing/*", s.static.ServeHTTP)
		get(ogImage, s.static.ServeHTTP)
		get("/assets/{sprite:beast-[0-9]+\\.png}", s.static.ServeHTTP)
		get("/assets/{emblem:emblem-[a-z]+\\.png}", s.static.ServeHTTP)
		get("/guide-images/{image:guide-[a-z-]+\\.png}", s.static.ServeHTTP)
		// Versioned game files (name.<content hash>.ext and /assets/<revision>/…) are public
		// too, so a CDN can cache them: each URL names one file's content forever, and the
		// static handler 404s any hash or revision that isn't today's. Unversioned names
		// such as /game.wasm still need a session.
		get("/{file:[a-z_]+\\.[0-9a-f]+\\.(js|css|wasm)}", s.static.ServeHTTP)
		get("/assets/{revision:[0-9a-f]+}/*", s.static.ServeHTTP)
		for _, icon := range []string{"/favicon.ico", "/icon-192.png", "/apple-touch-icon.png"} {
			get(icon, s.static.ServeHTTP)
		}
		for page, file := range map[string]string{"/credits": "/credits.html", "/docs": "/docs.html"} {
			get(page, func(w http.ResponseWriter, r *http.Request) {
				r = r.Clone(r.Context())
				r.URL.Path = file
				s.static.ServeHTTP(w, r)
			})
		}
	}
	r.Group(func(r chi.Router) {
		r.Use(s.requireSession)
		s.gameRoutes(r)
	})
	return r
}

func (s *Server) gameRoutes(r chi.Router) {
	r.Get("/auth/session", s.sessionInfo)
	r.Get("/play", s.socket)
	if s.static != nil {
		r.Handle("/*", s.static)
	}
}

// ogImage is the social preview image's permanent URL, which web.Handler serves; link
// previews keep the URL they were published with.
const ogImage = "/og/lowtide.png"

// legacyUpdate is UpdateRequired for pages from before builds were named, which don't know
// it. Every one of them reloads, without a message, when its rider is on a map it doesn't
// have (knownMap). Only Kind and the position are sent, so any older Player decodes it.
var legacyUpdate = map[string]any{"Kind": protocol.State, "Player": map[string]any{"Pos": map[string]any{"Map": -1}}}

// updateRequired tells a page running another client build to reload, before it joins
// the world, so it never replaces the rider's connection from an up-to-date page.
func (s *Server) updateRequired(w http.ResponseWriter, r *http.Request, legacy bool) {
	origin, _ := url.Parse(s.origin)
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: []string{origin.Scheme + "://" + origin.Host}})
	if err != nil {
		return
	}
	defer ws.CloseNow()
	var notice any = protocol.Message{Kind: protocol.UpdateRequired}
	if legacy {
		notice = legacyUpdate
	}
	raw, err := msgpack.Marshal(notice)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if ws.Write(ctx, websocket.MessageBinary, raw) == nil {
		ws.Close(websocket.StatusNormalClosure, "client update required")
	}
}

func (s *Server) checkOrigin(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("Origin"), s.origin)
}

func (s *Server) socket(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	reject := func(status int, reason string) {
		s.log.Info("rejected game connection", "ip", ip, "reason", reason)
		http.Error(w, reason, status)
	}
	if !s.checkOrigin(r) {
		reject(http.StatusForbidden, "Origin not allowed")
		return
	}
	if build := r.URL.Query().Get("build"); s.build != "" && build != s.build {
		s.log.Info("client update required", "ip", ip, "client_build", build, "server_build", s.build)
		s.updateRequired(w, r, build == "")
		return
	}
	// requireSession has resolved the player from the session cookie; clients never name themselves.
	signedIn := sessionFrom(r)
	s.mu.Lock()
	if s.closed || len(s.peers) >= maxPeers && s.peers[signedIn.PlayerID] == nil {
		s.mu.Unlock()
		reject(http.StatusServiceUnavailable, "World is full or shutting down")
		return
	}
	// Guest expiry deletes under s.mu, so a guest's session is checked again under it,
	// after requireSession, to keep an expired guest from playing on.
	gone := false
	load := func() (game.Player, error) {
		if signedIn.Guest {
			if _, err := s.db.Session(signedIn.hash, time.Now()); err != nil {
				gone = errors.Is(err, sql.ErrNoRows)
				return game.Player{}, err
			}
		}
		p, err := s.db.Load(signedIn.PlayerID)
		if err != nil {
			return p, err
		}
		return p, s.loadDuelWins(&p)
	}
	p, err := load()
	var replaced *peer
	for err == nil {
		old := s.peers[p.ID]
		if old == nil {
			break
		}
		// The newest connection wins. A phone that woke up or reopened the page must not
		// wait for the server to notice its previous, possibly dead, connection.
		ws := old.ws
		old.closing = true
		s.mu.Unlock()
		s.log.Info("player connection replaced", "player_id", p.ID, "ip", ip)
		if ws != nil {
			// Browsers can't see close codes through the WebSocket library, so say it in-band.
			if raw, err := msgpack.Marshal(protocol.Message{Kind: protocol.Replaced}); err == nil {
				ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
				ws.Write(ctx, websocket.MessageBinary, raw)
				cancel()
			}
		}
		// Cancelling closes the socket without waiting for an old, possibly dead, client to reply.
		old.cancel()
		<-old.done
		s.mu.Lock()
		replaced = old
		if s.closed {
			s.endBattle(old, resultCancelled, time.Now())
			s.leave(old)
			s.mu.Unlock()
			reject(http.StatusServiceUnavailable, "World is shutting down")
			return
		}
		// Reload after the previous connection saved its final state.
		p, err = load()
	}
	if err != nil {
		if replaced != nil {
			s.endBattle(replaced, resultError, time.Now())
			s.leave(replaced)
		}
		s.mu.Unlock()
		if gone {
			reject(http.StatusUnauthorized, "not signed in")
			return
		}
		s.log.Error("load player", "player_id", signedIn.PlayerID, "err", err)
		http.Error(w, "Could not load player", 500)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	c := &peer{p: p, ip: ip, guest: signedIn.Guest, session: signedIn.hash, expires: signedIn.Expires, cancel: cancel, done: make(chan struct{}), in: make(chan request, 8), out: make(chan []byte, 24), saved: p.Clone()}
	if replaced != nil {
		// The rider's battle moves to the newer connection, which goes on logging it.
		c.run, replaced.run = replaced.run, nil
	}
	resuming := s.duels[p.ID]
	s.peers[p.ID] = c
	s.mu.Unlock()
	defer close(c.done)
	defer func() {
		cancel()
		s.mu.Lock()
		defer s.mu.Unlock()
		switch {
		case s.closed:
			s.endBattle(c, resultCancelled, time.Now())
		case !c.closing:
			s.endBattle(c, resultDisconnect, time.Now())
		}
		if s.peers[p.ID] == c {
			// A replaced connection's rider stays connected through the newer one.
			if !c.closing {
				s.leave(c)
			}
			if c.invite != nil {
				c.invite.clear("A rider disconnected.")
			}
			if c.trade != nil {
				c.trade.end(c.p.Name + " left. Nothing was traded.")
			}
			if c.game != nil {
				c.game.detach(c, time.Now())
			}
			s.flush(c)
			if c.ws != nil {
				s.markSeen(c, time.Now())
			}
			delete(s.peers, p.ID)
		}
	}()

	origin, _ := url.Parse(s.origin)
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: []string{origin.Scheme + "://" + origin.Host}})
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(protocol.MaxPacket)
	s.mu.Lock()
	if s.closed || c.closing || ctx.Err() != nil {
		replaced := c.closing && !s.closed
		s.mu.Unlock()
		if replaced {
			// A newer connection took over before this handshake finished, so it couldn't be
			// told then; say it now, or this tab would reconnect and take the rider back.
			if raw, err := msgpack.Marshal(protocol.Message{Kind: protocol.Replaced}); err == nil {
				wctx, wcancel := context.WithTimeout(context.Background(), 2*time.Second)
				ws.Write(wctx, websocket.MessageBinary, raw)
				wcancel()
			}
		}
		return
	}
	c.ws = ws
	s.markSeen(c, time.Now())
	if resuming != nil {
		s.resumeDuel(c, resuming, time.Now())
	}
	s.join(c)
	s.trackBattle(c, resultError, true, time.Now())
	c.state(s.pendingDuel(c))
	c.sendStreak(s.streak.Status(c.p.Streak, time.Now()))
	s.mu.Unlock()
	go c.write(ctx, ws)
	tokens, last := 16.0, time.Now()
	for {
		typ, raw, err := ws.Read(ctx)
		if err != nil {
			return
		}
		now := time.Now()
		tokens = min(16, tokens+now.Sub(last).Seconds()*16) - 1
		last = now
		if tokens < 0 {
			ws.Close(websocket.StatusPolicyViolation, "Too many requests")
			return
		}
		intent, err := protocol.Decode(raw)
		if typ != websocket.MessageBinary || err != nil {
			c.send(protocol.Message{Kind: protocol.Error, Error: "Invalid gameplay packet."})
			continue
		}
		if intent.Op == protocol.Probe {
			c.send(protocol.Message{Kind: protocol.ProbeReply, ProbeID: intent.Arg})
			continue
		}
		select {
		case c.in <- request{intent, now}:
		default:
			ws.Close(websocket.StatusPolicyViolation, "Gameplay queue full")
			return
		}
	}
}

func (c *peer) write(ctx context.Context, ws *websocket.Conn) {
	defer c.cancel()
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case raw := <-c.out:
			timeout, cancel := context.WithTimeout(ctx, 4*time.Second)
			err := ws.Write(timeout, websocket.MessageBinary, raw)
			cancel()
			if err != nil {
				return
			}
		case <-ping.C:
			timeout, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := ws.Ping(timeout)
			cancel()
			if err != nil {
				return
			}
		}
	}
}

func (c *peer) send(m protocol.Message) {
	raw, err := msgpack.Marshal(m)
	if err != nil {
		slog.Error("encode message", "kind", m.Kind, "err", err)
		c.cancel()
		return
	}
	c.enqueue(raw)
}

func (c *peer) enqueue(raw []byte) {
	select {
	case c.out <- raw:
	default:
		c.cancel()
	}
}

func (c *peer) state(result *game.Result) {
	p := c.p
	if m := c.game; m != nil {
		side := m.side(c.p.ID)
		other := 1 - side
		p.Party = m.duel.Parties[side]
		p.Battle = &game.Battle{Duel: true, MatchID: m.id, Waiting: m.paused() || m.duel.Waiting(side), Title: "Duel · " + m.peers[other].p.Name,
			OpponentID: m.peers[other].p.ID,
			Active:     m.duel.Active[side], Foes: []game.Monster{m.duel.Parties[other][m.duel.Active[other]]}, Log: m.duel.Log}
		p.Battle.OpponentAway = !m.away[other].IsZero()
		if p.Battle.OpponentAway {
			p.Battle.RemainingMS = max(0, time.Until(m.away[other].Add(m.grace[other])).Milliseconds())
		} else if !m.paused() {
			p.Battle.RemainingMS = max(0, time.Until(m.deadline).Milliseconds())
		}
	}
	c.send(protocol.Message{Kind: protocol.State, Player: &p, Result: result})
}

func (s *Server) process(c *peer, i protocol.Intent, now time.Time) (travelled bool) {
	if i.Op == game.ActNickname || i.Op == game.ActResetNickname {
		s.nickname(c, i, now)
		return
	}
	if i.Op == game.ActResync {
		c.state(nil)
		c.seen = false
		if c.trade != nil {
			c.send(protocol.Message{Kind: protocol.Trade, Trade: c.trade.view(c.trade.side(c))})
		}
		return
	}
	if i.Op >= game.ActTradeOffer && i.Op <= game.ActTradeCancel {
		s.tradeAct(c, i, now)
		return
	}
	if c.trade != nil {
		c.reject("Finish or cancel your trade first.")
		return
	}
	if i.Op == game.ActTravelMap || i.Op == game.ActTravelPlayer {
		return s.travel(c, i)
	}
	if i.Op == game.ActEmote {
		s.emote(c, i.Arg)
		return
	}
	if i.Op >= game.ActChallenge && i.Op <= game.ActDecline || i.Op == game.ActCancelInvite || i.Op == game.ActTrade {
		s.challenge(c, i, now)
		return
	}
	if c.game != nil {
		c.game.act(s, c, i, now)
		return
	}
	if i.Match != 0 {
		c.reject("That duel is no longer active.")
		return
	}
	switch i.Op {
	case game.ActOnline:
		s.roster(c, now)
		return
	case game.ActInteract:
		s.interact(c, s.peers[int64(i.Arg)], protocol.Interaction, now)
		return
	case game.ActProfile:
		s.interact(c, s.peers[int64(i.Arg)], protocol.TrainerProfile, now)
		return
	case game.ActDirectory:
		s.directory(c, protocol.ParsePage(i.Turn), now)
		return
	case game.ActDirectoryProfile:
		s.directoryProfile(c, int64(i.Arg), now)
		return
	case game.ActRecords, game.ActHistory, game.ActDuelDetail:
		s.records(c, i, now)
		return
	case game.ActTalk:
		if len(c.p.Party) != 0 && !c.battling() && s.talkRider(c, now) {
			return
		}
	case game.ActBattle:
		if c.invite != nil {
			c.reject("Answer or cancel your duel challenge before battling a trainer.")
			return
		}
	}
	before, dirty := c.p, c.dirty
	if i.Op != game.ActMove {
		before = c.p.Clone()
	}
	next := before.Streak.Qualify(now)
	result, err := c.p.ActWithXP(i.Op, i.Arg, i.Turn, now, s.streak.Multiplier(next, now), s.crowd)
	if err != nil {
		var speech game.Speech
		errors.As(err, &speech)
		c.send(protocol.Message{Kind: protocol.Error, Error: err.Error(), Speaker: speech.Speaker})
		return
	}
	if o := result.Offer; o != nil {
		s.hold(c, o.NPC, now.Add(talkHold))
	} else if b := c.p.Battle; i.Op == game.ActBattle && b != nil {
		s.hold(c, b.Trainer, now.Add(talkHold))
	} else if i.Op == game.ActTalk && result.Speaker != "" {
		at := game.Pos{Map: c.p.Pos.Map, X: c.p.Pos.X + game.DX[c.p.Dir], Y: c.p.Pos.Y + game.DY[c.p.Dir]}
		for n, npc := range s.crowd.Map(at.Map).NPCs {
			if npc.X == at.X && npc.Y == at.Y {
				s.hold(c, n, now.Add(talkHold))
			}
		}
	}
	var streak *game.StreakStatus
	if next != before.Streak && qualifies(i.Op, before, c.p) {
		view := s.stageStreak(&c.p, next, now)
		streak = &view
	}
	if i.Op == game.ActMove {
		c.dirty = c.dirty || before.Pos != c.p.Pos || before.Dir != c.p.Dir
		if streak == nil && c.p.Battle == nil && before.Visits == c.p.Visits {
			return
		}
	}
	if err := s.save(c); err != nil {
		c.p, c.dirty = before, dirty
		s.log.Error("save player", "player_id", c.p.ID, "err", err)
		c.send(protocol.Message{Kind: protocol.Error, Error: "Could not save your action. Try again."})
		return
	}
	if i.Op == game.ActMove && c.p.Battle == nil && streak == nil {
		return
	}
	s.trackBattle(c, outcome(result), false, now)
	c.state(&result)
	if streak != nil {
		c.sendStreak(*streak)
	}
	return
}

// save stores c's changes since it was last saved.
func (s *Server) save(c *peer) error {
	if err := s.db.Update(c.saved, c.p); err != nil {
		return err
	}
	c.saved, c.dirty = c.p.Clone(), false
	return nil
}

// flush saves the positions of riders who walked since they were last saved, in one
// transaction. Every other change is saved as it happens.
func (s *Server) flush(peers ...*peer) {
	var moved []game.Player
	for _, c := range peers {
		if c.dirty {
			moved = append(moved, c.p)
		}
	}
	if len(moved) == 0 {
		return
	}
	if err := s.db.SavePositions(moved); err != nil {
		s.log.Error("save positions", "players", len(moved), "err", err)
		return
	}
	for _, c := range peers {
		if c.dirty {
			c.saved.Pos, c.saved.Dir, c.dirty = c.p.Pos, c.p.Dir, false
		}
	}
}

// talkHold is how long a patrolling NPC stands still after a rider talks to them; a battle
// with a trainer holds them for as long as it lasts (npcWait).
const talkHold = 8 * time.Second

// hold stops NPC n on c's map until until, turned toward c.
func (s *Server) hold(c *peer, n int, until time.Time) {
	m := s.crowd.Map(c.p.Pos.Map)
	if n < 0 || n >= len(m.NPCs) {
		return
	}
	npc := m.NPCs[n]
	for d := range game.DX {
		if npc.X+game.DX[d] == c.p.Pos.X && npc.Y+game.DY[d] == c.p.Pos.Y {
			s.crowd.Hold(c.p.Pos.Map, n, until, d)
		}
	}
}

// npcWait keeps NPC n of map m from stepping from one tile to the next while a rider stands
// there, faces it from beside it, or battles it.
func (s *Server) npcWait(m, n int, from, to game.Pos) bool {
	for _, c := range s.peers {
		if !c.online() || c.p.Pos.Map != m || len(c.p.Party) == 0 {
			continue
		}
		if c.p.Pos == to || c.p.Pos.X+game.DX[c.p.Dir] == from.X && c.p.Pos.Y+game.DY[c.p.Dir] == from.Y {
			return true
		}
		if b := c.p.Battle; b != nil && !b.Wild && !b.Duel && b.Trainer == n {
			return true
		}
	}
	return false
}

// replicate sends each rider what changed on their map this tick: other riders, and npcs,
// the patrolling NPCs that stepped or turned.
func (s *Server) replicate(tick int64, npcs []game.NPCStep) {
	var candidates [maxPeers]protocol.Avatar
	n, online := 0, 0
	for _, c := range s.peers {
		if !c.online() {
			continue
		}
		online++
		if len(c.p.Party) != 0 {
			candidates[n] = c.avatar()
			n++
		}
	}
	slices.SortFunc(candidates[:n], func(a, b protocol.Avatar) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	var buf, changed [maxPeers]protocol.Avatar
	var moved [maxPeers]protocol.AvatarStep
	var left [maxPeers]int64
	for _, c := range s.peers {
		if !c.online() {
			continue
		}
		view := buf[:0]
		for _, a := range candidates[:n] {
			if a.ID != c.p.ID && a.Pos.Map == c.p.Pos.Map {
				view = append(view, a)
			}
		}
		reset := !c.seen || c.pos.Map != c.p.Pos.Map
		updates, departed, steps := changed[:0], left[:0], moved[:0]
		if reset {
			updates = view
		} else {
			old := c.nearby
			for _, a := range view {
				for len(old) > 0 && old[0].ID < a.ID {
					departed = append(departed, old[0].ID)
					old = old[1:]
				}
				if len(old) > 0 && old[0].ID == a.ID {
					if old[0] != a {
						if old[0].Name == a.Name && old[0].Appearance == a.Appearance && old[0].Battling == a.Battling {
							steps = append(steps, protocol.AvatarStep{ID: a.ID, X: a.Pos.X, Y: a.Pos.Y, Dir: a.Dir})
						} else {
							updates = append(updates, a)
						}
					}
					old = old[1:]
				} else {
					updates = append(updates, a)
				}
			}
			for _, a := range old {
				departed = append(departed, a.ID)
			}
		}
		changes := npcs
		if reset {
			s.walkers = s.crowd.Walkers(c.p.Pos.Map, s.walkers[:0])
			changes = s.walkers
		}
		walked := s.walked[:0]
		for _, step := range changes {
			if step.Map == c.p.Pos.Map {
				walked = append(walked, protocol.AvatarStep{ID: int64(step.NPC), X: step.X, Y: step.Y, Dir: step.Dir})
			}
		}
		s.walked = walked
		if !reset && len(walked) == 0 && !c.moveChanged && c.pos == c.p.Pos && c.dir == c.p.Dir && c.visits == c.p.Visits && c.onlineCount == online && len(updates)+len(steps)+len(departed) == 0 {
			continue
		}
		c.pos, c.dir, c.seen = c.p.Pos, c.p.Dir, true
		c.nearby = append(c.nearby[:0], view...)
		packet := protocol.Message{Kind: protocol.World, Pos: &c.pos, Dir: c.dir, Nearby: updates, Steps: steps, Left: departed, NPCs: walked, Reset: reset}
		if len(updates)+len(steps)+len(walked) != 0 {
			packet.Tick = tick
		}
		if reset || c.onlineCount != online {
			packet.Online, c.onlineCount = online, online
		}
		if c.moveChanged {
			packet.Move = &c.move
			c.moveChanged = false
		}
		if reset || c.p.Visits != c.visits {
			packet.Visits = c.p.Visits
			c.visits = c.p.Visits
		}
		c.send(packet)
	}
}

func (s *Server) Run(ctx context.Context) {
	started := time.Now()
	tick := time.NewTicker(tickInterval)
	save := time.NewTicker(5 * time.Second)
	expire := time.NewTicker(time.Hour)
	defer tick.Stop()
	defer save.Stop()
	defer expire.Stop()
	s.expire(time.Now())
	for {
		select {
		case now := <-expire.C:
			s.expire(now)
		case <-ctx.Done():
			s.mu.Lock()
			s.closed = true
			s.flush(slices.Collect(maps.Values(s.peers))...)
			for _, c := range s.peers {
				if c.ws != nil {
					s.markSeen(c, time.Now())
				}
				s.endBattle(c, resultCancelled, time.Now())
				s.leave(c)
				c.cancel()
			}
			for id, m := range s.duels {
				if id == m.peers[0].p.ID {
					s.battles.Add(-1)
					s.endDuelRuns(m, resultCancelled, -1, time.Now())
				}
			}
			clear(s.peers)
			clear(s.duels)
			s.mu.Unlock()
			s.maintenance.Wait()
			return
		case <-save.C:
			s.mu.Lock()
			s.flush(slices.Collect(maps.Values(s.peers))...)
			s.mu.Unlock()
		case scheduled := <-tick.C:
			s.mu.Lock()
			now := time.Now()
			// Use the latest elapsed simulation slot, not the handler's jittery
			// wall-clock time or a stale tick waiting behind a database commit.
			slot := int64((max(scheduled.Sub(started), now.Sub(started)-tickInterval/2) + tickInterval/2) / tickInterval)
			for id, m := range s.duels {
				if id == m.peers[0].p.ID {
					m.expire(s, now)
				}
			}
			for _, c := range s.peers {
				if !c.online() {
					continue
				}
				s.processQueue(c, slot, time.Now)
				if now.UnixMilli() >= c.streakReset {
					c.sendStreak(s.streak.Status(c.p.Streak, time.Now()))
				}
			}
			for _, c := range s.peers {
				if i := c.invite; i != nil && (!now.Before(i.until) || !canDuel(i.from, i.to)) {
					i.clear(i.noun() + " no longer available.")
				}
				if t := c.trade; t != nil && !now.Before(t.until) {
					t.end("The trade timed out. Nothing was traded.")
				}
			}
			s.replicate(slot, s.crowd.Advance(now, s.npcWait))
			s.beckon(now)
			s.mu.Unlock()
		}
	}
}

// expire removes expired sessions and sign-in attempts and closes connections whose
// session has ended. The players themselves are kept.
func (s *Server) expire(now time.Time) {
	if n, err := s.db.DeleteExpiredSessions(now); err != nil {
		s.log.Error("delete expired sessions", "err", err)
	} else if n > 0 {
		s.log.Info("deleted expired sessions", "count", n)
	}
	s.authMu.Lock()
	for k, a := range s.attempts {
		if now.After(a.expires) {
			delete(s.attempts, k)
		}
	}
	for k, c := range s.choices {
		if now.After(c.expires) {
			delete(s.choices, k)
		}
	}
	s.authMu.Unlock()
	go s.disconnect(func(c *peer) bool { return now.After(c.expires) })
	if !s.cleaning.Swap(true) {
		s.maintenance.Add(1)
		go func() {
			defer s.maintenance.Done()
			defer s.cleaning.Store(false)
			s.expireGuests(now)
		}()
	}
}

// expireGuests deletes the guests that haven't played for guestLifetime, except those
// connected or in a duel. Each is checked and deleted under the simulation lock, one at a
// time so play never waits long, and the deletion checks again that the player is still
// an inactive guest, so a guest that links Discord or plays meanwhile is kept.
func (s *Server) expireGuests(now time.Time) {
	cutoff := now.Add(-guestLifetime)
	// Activity is otherwise recorded when a rider leaves, which a crash skips, so guests
	// still playing are recorded here first.
	s.mu.Lock()
	var playing []int64
	for id, c := range s.peers {
		if c.guest {
			playing = append(playing, id)
		}
	}
	s.mu.Unlock()
	for _, id := range playing {
		if err := s.db.MarkSeen(id, now); err != nil {
			s.log.Error("record last seen", "player_id", id, "err", err)
		}
	}
	removed, after := 0, int64(0)
	defer func() { s.log.Info("expired guest accounts removed", "count", removed) }()
	for {
		ids, err := s.db.StaleGuests(cutoff, after, 500)
		if err != nil {
			s.log.Error("list expired guests", "err", err)
			return
		}
		for _, id := range ids {
			after = id
			s.mu.Lock()
			if s.closed {
				s.mu.Unlock()
				return
			}
			deleted := false
			if s.peers[id] == nil && s.duels[id] == nil {
				deleted, err = s.db.DeleteGuest(id, cutoff)
			}
			s.mu.Unlock()
			if err != nil {
				s.log.Error("delete expired guest", "player_id", id, "err", err)
			}
			if deleted {
				removed++
			}
		}
		if len(ids) < 500 {
			return
		}
	}
}

func ValidOrigin(raw string) error {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery ||
		(u.Scheme != "http" && u.Scheme != "https") || !strings.EqualFold(raw, u.Scheme+"://"+u.Host) ||
		strings.ContainsAny(u.Host, "*?[]") && net.ParseIP(u.Hostname()) == nil {
		return fmt.Errorf("origin must be an exact http(s) origin with no trailing slash")
	}
	return nil
}
