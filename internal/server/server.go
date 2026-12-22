package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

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
	dirty       bool
	seen        bool
	pos         game.Pos
	dir         int
	nearby      []protocol.Avatar
	visits      uint64
	game        *match
	invite      invitation
	nextInvite  time.Time
}

type Server struct {
	db     *storage.DB
	static http.Handler
	origin string
	secure bool
	oauth  oauth2.Config
	// userURL is Discord's /users/@me; client bounds Discord requests.
	userURL  string
	client   *http.Client
	mu       sync.Mutex
	peers    map[int64]*peer
	closed   bool
	authMu   sync.Mutex
	attempts map[string]attempt
	limits   map[string]*rate.Limiter
	// authRate limits sign-in requests per address, with a burst of 10.
	authRate     rate.Limit
	trustedProxy net.IP
}

// New expects a Config validated by ConfigFromEnv or built by tests.
func New(db *storage.DB, static http.Handler, c Config) *Server {
	userURL := c.UserURL
	if userURL == "" {
		userURL = "https://discord.com/api/users/@me"
	}
	return &Server{db: db, static: static, origin: c.PublicURL, secure: strings.HasPrefix(c.PublicURL, "https://"),
		oauth: newOAuth(c), userURL: userURL, client: &http.Client{Timeout: 10 * time.Second},
		peers: make(map[int64]*peer), attempts: make(map[string]attempt), limits: make(map[string]*rate.Limiter), authRate: rate.Every(3 * time.Second), trustedProxy: net.ParseIP(c.TrustedProxy)}
}

func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Referrer-Policy", "same-origin")
			w.Header().Set("X-Frame-Options", "DENY")
			next.ServeHTTP(w, r)
		})
	})
	r.Get("/", s.home)
	r.Get("/auth/discord/login", s.discordLogin)
	r.Get("/auth/discord/callback", s.discordCallback)
	r.Post("/auth/logout", s.logout)
	if s.static != nil {
		// The sign-in page's fonts and the artwork credits are the only game files served before signing in.
		r.Get("/fonts/*", s.static.ServeHTTP)
		r.Get("/credits", func(w http.ResponseWriter, r *http.Request) {
			r = r.Clone(r.Context())
			r.URL.Path = "/credits.html"
			s.static.ServeHTTP(w, r)
		})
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
	atlas := game.WorldAtlas()
	r.Get("/maps/atlas", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-cache")
		if err := json.NewEncoder(w).Encode(atlas); err != nil {
			log.Printf("atlas response: %v", err)
		}
	})
	r.Get("/maps/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(chi.URLParam(r, "id"))
		if err != nil || id < 0 || id >= len(game.World) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-cache")
		if err := json.NewEncoder(w).Encode(game.World[id]); err != nil {
			log.Printf("map response: %v", err)
		}
	})
	if s.static != nil {
		r.Handle("/*", s.static)
	}
}

func (s *Server) checkOrigin(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("Origin"), s.origin)
}

func (s *Server) socket(w http.ResponseWriter, r *http.Request) {
	reject := func(status int, reason string) {
		log.Printf("rejected game connection from %s: %s", r.RemoteAddr, reason)
		http.Error(w, reason, status)
	}
	if !s.checkOrigin(r) {
		reject(http.StatusForbidden, "Origin not allowed")
		return
	}
	// requireSession has resolved the player from the session cookie; clients never name themselves.
	signedIn := sessionFrom(r)
	s.mu.Lock()
	if s.closed || len(s.peers) >= maxPeers {
		s.mu.Unlock()
		reject(http.StatusServiceUnavailable, "World is full or shutting down")
		return
	}
	p, err := s.db.Load(signedIn.PlayerID)
	for err == nil {
		old := s.peers[p.ID]
		if old == nil {
			break
		}
		// The newest connection wins. A phone that woke up or reopened the page must not
		// wait for the server to notice its previous, possibly dead, connection.
		ws := old.ws
		s.mu.Unlock()
		log.Printf("rider %d reconnected from %s; closing the previous connection", p.ID, r.RemoteAddr)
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
		if s.closed {
			s.mu.Unlock()
			reject(http.StatusServiceUnavailable, "World is shutting down")
			return
		}
		// Reload after the previous connection saved its final state.
		p, err = s.db.Load(signedIn.PlayerID)
	}
	if err != nil {
		s.mu.Unlock()
		log.Printf("load player %d: %v", signedIn.PlayerID, err)
		http.Error(w, "Could not load player", 500)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	c := &peer{p: p, session: signedIn.hash, expires: signedIn.Expires, cancel: cancel, done: make(chan struct{}), in: make(chan request, 8), out: make(chan []byte, 24), dirty: true}
	s.peers[p.ID] = c
	s.mu.Unlock()
	defer close(c.done)
	defer func() {
		cancel()
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.peers[p.ID] == c {
			if c.game != nil {
				c.game.end(1-c.game.side(c), "The other trainer disconnected.")
			}
			s.flush(c)
			delete(s.peers, p.ID)
		}
	}()

	origin, _ := url.Parse(s.origin)
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: []string{origin.Scheme + "://" + origin.Host}})
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(protocol.MaxIntent)
	s.mu.Lock()
	c.ws = ws
	c.state(nil)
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
		log.Printf("encode: %v", err)
		c.cancel()
		return
	}
	select {
	case c.out <- raw:
	default:
		c.cancel()
	}
}

func (c *peer) state(result *game.Result) {
	p := c.p
	if m := c.game; m != nil {
		side := m.side(c)
		other := 1 - side
		p.Party = m.duel.Parties[side]
		p.Battle = &game.Battle{Duel: true, Waiting: m.duel.Waiting(side), Title: "Duel · " + m.peers[other].p.Name,
			Active: m.duel.Active[side], Foes: []game.Monster{m.duel.Parties[other][m.duel.Active[other]]}, Log: m.duel.Log}
	}
	c.send(protocol.Message{Kind: protocol.State, Player: &p, Result: result})
}

func (s *Server) process(c *peer, i protocol.Intent, now time.Time) {
	if i.Op == game.ActResync {
		c.state(nil)
		c.seen = false
		return
	}
	if i.Op >= game.ActChallenge && i.Op <= game.ActDecline {
		s.challenge(c, i, now)
		return
	}
	if c.game != nil {
		c.game.act(c, i, now)
		return
	}
	before := c.p
	if i.Op != game.ActMove {
		before = c.p.Clone()
	}
	result, err := c.p.Act(i.Op, i.Arg, i.Turn, now)
	if err != nil {
		c.send(protocol.Message{Kind: protocol.Error, Error: err.Error()})
		return
	}
	if i.Op == game.ActMove {
		c.dirty = c.dirty || before.Pos != c.p.Pos || before.Dir != c.p.Dir
		if c.p.Battle == nil && before.Visits == c.p.Visits {
			return
		}
	}
	if err := s.db.Save(c.p); err != nil {
		c.p = before
		log.Printf("save player %d: %v", c.p.ID, err)
		c.send(protocol.Message{Kind: protocol.Error, Error: "Could not save your action. Try again."})
		return
	}
	c.dirty = false
	if i.Op == game.ActMove && c.p.Battle == nil {
		return
	}
	c.state(&result)
}

func (s *Server) flush(c *peer) {
	if c.dirty {
		if err := s.db.Save(c.p); err != nil {
			log.Printf("save position for %d: %v", c.p.ID, err)
			return
		}
		c.dirty = false
	}
}

func (s *Server) replicate() {
	var candidates [maxPeers]protocol.Avatar
	n := 0
	for _, c := range s.peers {
		if len(c.p.Party) != 0 {
			candidates[n] = protocol.Avatar{ID: c.p.ID, Name: c.p.Name, Pos: c.p.Pos, Dir: c.p.Dir, Appearance: c.p.Appearance}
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
	var left [maxPeers]int64
	for _, c := range s.peers {
		view := buf[:0]
		for _, a := range candidates[:n] {
			if a.ID != c.p.ID && game.Nearby(a.Pos, c.p.Pos, 13) {
				view = append(view, a)
			}
		}
		reset := !c.seen || c.pos.Map != c.p.Pos.Map
		updates, departed := changed[:0], left[:0]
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
						updates = append(updates, a)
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
		if !reset && !c.moveChanged && c.pos == c.p.Pos && c.dir == c.p.Dir && c.visits == c.p.Visits && len(updates) == 0 && len(departed) == 0 {
			continue
		}
		c.pos, c.dir, c.seen = c.p.Pos, c.p.Dir, true
		c.nearby = append(c.nearby[:0], view...)
		packet := protocol.Message{Kind: protocol.World, Pos: &c.pos, Dir: c.dir, Nearby: updates, Left: departed, Reset: reset}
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
			for _, c := range s.peers {
				s.flush(c)
				c.cancel()
			}
			clear(s.peers)
			s.mu.Unlock()
			return
		case <-save.C:
			s.mu.Lock()
			for _, c := range s.peers {
				s.flush(c)
			}
			s.mu.Unlock()
		case scheduled := <-tick.C:
			s.mu.Lock()
			now := time.Now()
			// Use the latest elapsed simulation slot, not the handler's jittery
			// wall-clock time or a stale tick waiting behind a database commit.
			slot := int64((max(scheduled.Sub(started), now.Sub(started)-tickInterval/2) + tickInterval/2) / tickInterval)
			for _, c := range s.peers {
				if c.game != nil && !now.Before(c.game.deadline) {
					c.game.end(-1, "Duel ended due to inactivity.")
				}
				if c.invite.from != 0 && !now.Before(c.invite.until) {
					c.invite = invitation{}
					c.send(protocol.Message{Kind: protocol.Invite})
				}
				s.processQueue(c, slot, now)
			}
			s.replicate()
			s.mu.Unlock()
		}
	}
}

// expire removes expired sessions and sign-in attempts and closes connections whose
// session has ended. The players themselves are kept.
func (s *Server) expire(now time.Time) {
	if n, err := s.db.DeleteExpiredSessions(now); err != nil {
		log.Printf("delete expired sessions: %v", err)
	} else if n > 0 {
		log.Printf("deleted %d expired sessions", n)
	}
	s.authMu.Lock()
	for k, a := range s.attempts {
		if now.After(a.expires) {
			delete(s.attempts, k)
		}
	}
	s.authMu.Unlock()
	go s.disconnect(func(c *peer) bool { return now.After(c.expires) })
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
