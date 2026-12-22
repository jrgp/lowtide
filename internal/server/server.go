package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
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
	"lowtide/internal/game"
	"lowtide/internal/protocol"
	"lowtide/internal/storage"
)

const (
	tickInterval = 50 * time.Millisecond
	stepInterval = 150 * time.Millisecond
	maxPeers     = 128
	cookieName   = "lowtide_session"
)

type peer struct {
	p          game.Player
	cancel     context.CancelFunc
	ws         *websocket.Conn
	done       chan struct{}
	in         chan protocol.Intent
	out        chan []byte
	lastMove   time.Time
	dirty      bool
	seen       bool
	pos        game.Pos
	dir        int
	nearby     []protocol.Avatar
	visits     uint64
	game       *match
	invite     invitation
	nextInvite time.Time
}

type Server struct {
	db          *storage.DB
	static      http.Handler
	origin      string
	mu          sync.Mutex
	peers       map[int64]*peer
	closed      bool
	newSessions float64
	lastSession time.Time
}

func New(db *storage.DB, static http.Handler, origin string) *Server {
	return &Server{db: db, static: static, origin: origin, peers: make(map[int64]*peer), newSessions: 24}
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
	r.Post("/session", s.session)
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
		r.Mount("/", s.static)
	}
	return r
}

func (s *Server) expectedOrigin(r *http.Request) string {
	if s.origin != "" {
		return s.origin
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func (s *Server) checkOrigin(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("Origin"), s.expectedOrigin(r))
}

func tokenHash(r *http.Request) []byte {
	c, err := r.Cookie(cookieName)
	if err != nil || len(c.Value) != 64 {
		return nil
	}
	raw, err := hex.DecodeString(c.Value)
	if err != nil {
		return nil
	}
	sum := sha256.Sum256(raw)
	return sum[:]
}

func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	if !s.checkOrigin(r) {
		http.Error(w, "Origin not allowed", http.StatusForbidden)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if hash := tokenHash(r); hash != nil {
		if _, err := s.db.Load(hash); err == nil {
			// Re-issue known riders so older Strict cookies become Lax and active riders never expire.
			c, _ := r.Cookie(cookieName)
			s.setCookie(w, r, c.Value)
			w.WriteHeader(http.StatusNoContent)
			return
		} else if !errors.Is(err, sql.ErrNoRows) {
			log.Printf("load session: %v", err)
			http.Error(w, "Could not load session", 500)
			return
		}
	}
	now := time.Now()
	s.mu.Lock()
	s.newSessions = min(24, s.newSessions+now.Sub(s.lastSession).Seconds()*3)
	s.lastSession = now
	allowed := s.newSessions >= 1
	if allowed {
		s.newSessions--
	}
	s.mu.Unlock()
	if !allowed {
		w.Header().Set("Retry-After", "1")
		http.Error(w, "Too many new sessions", http.StatusTooManyRequests)
		return
	}
	raw := make([]byte, 32)
	rand.Read(raw)
	sum := sha256.Sum256(raw)
	if _, err := s.db.Create(sum[:]); err != nil {
		log.Printf("create session: %v", err)
		http.Error(w, "Could not create session", 500)
		return
	}
	s.setCookie(w, r, hex.EncodeToString(raw))
	log.Printf("new rider for %s", r.RemoteAddr)
	w.WriteHeader(http.StatusNoContent)
}

// The Origin check on /session and /play guards against cross-site use. Lax rather
// than Strict keeps WebKit from hiding the cookie when the game is opened from a
// link in another site or app, which would otherwise start a new rider.
func (s *Server) setCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", HttpOnly: true,
		Secure: strings.HasPrefix(s.expectedOrigin(r), "https://"), SameSite: http.SameSiteLaxMode, MaxAge: 365 * 86400})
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
	hash := tokenHash(r)
	if hash == nil {
		reject(http.StatusUnauthorized, "Session required")
		return
	}
	s.mu.Lock()
	if s.closed || len(s.peers) >= maxPeers {
		s.mu.Unlock()
		reject(http.StatusServiceUnavailable, "World is full or shutting down")
		return
	}
	p, err := s.db.Load(hash)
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
		p, err = s.db.Load(hash)
	}
	if err != nil {
		s.mu.Unlock()
		if errors.Is(err, sql.ErrNoRows) {
			reject(http.StatusUnauthorized, "Unknown session")
			return
		}
		log.Printf("socket session: %v", err)
		http.Error(w, "Could not load session", 500)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	c := &peer{p: p, cancel: cancel, done: make(chan struct{}), in: make(chan protocol.Intent, 8), out: make(chan []byte, 24), dirty: true}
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

	origin, _ := url.Parse(s.expectedOrigin(r))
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
		select {
		case c.in <- intent:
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
	if i.Op >= game.ActChallenge {
		s.challenge(c, i, now)
		return
	}
	if c.game != nil {
		c.game.act(c, i, now)
		return
	}
	if i.Op == game.ActMove && now.Sub(c.lastMove) < stepInterval {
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
		c.lastMove = now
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
			candidates[n] = protocol.Avatar{ID: c.p.ID, Name: c.p.Name, Pos: c.p.Pos, Dir: c.p.Dir}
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
		if !reset && c.pos == c.p.Pos && c.dir == c.p.Dir && c.visits == c.p.Visits && len(updates) == 0 && len(departed) == 0 {
			continue
		}
		c.pos, c.dir, c.seen = c.p.Pos, c.p.Dir, true
		c.nearby = append(c.nearby[:0], view...)
		packet := protocol.Message{Kind: protocol.World, Pos: &c.pos, Dir: c.dir, Nearby: updates, Left: departed, Reset: reset}
		if reset || c.p.Visits != c.visits {
			packet.Visits = c.p.Visits
			c.visits = c.p.Visits
		}
		c.send(packet)
	}
}

func (s *Server) Run(ctx context.Context) {
	tick := time.NewTicker(tickInterval)
	save := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	defer save.Stop()
	for {
		select {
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
		case <-tick.C:
			s.mu.Lock()
			now := time.Now()
			for _, c := range s.peers {
				if c.game != nil && !now.Before(c.game.deadline) {
					c.game.end(-1, "Duel ended due to inactivity.")
				}
				if c.invite.from != 0 && !now.Before(c.invite.until) {
					c.invite = invitation{}
					c.send(protocol.Message{Kind: protocol.Invite})
				}
				for n := len(c.in); n > 0; n-- {
					s.process(c, <-c.in, now)
				}
			}
			s.replicate()
			s.mu.Unlock()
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
