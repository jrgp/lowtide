package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/endpoints"
	"golang.org/x/time/rate"
	"lowtide/internal/game"
	"lowtide/internal/storage"
)

const (
	sessionLifetime = 30 * 24 * time.Hour
	// Guests can't sign in again, so their sessions last as long as browsers keep a cookie
	// and are renewed as they play; inactivity ends the guest itself (guestLifetime).
	guestSessionLifetime = 400 * 24 * time.Hour
	attemptLifetime      = 10 * time.Minute
	maxAttempts          = 4096
	attemptCookie        = "lowtide_oauth"
	// choiceCookie names a guest's pending choice between its progress and the player that
	// already has the Discord account it tried to link.
	choiceCookie = "lowtide_link"
)

// Config holds the deployment's public origin and Discord application credentials.
type Config struct {
	PublicURL    string
	ClientID     string
	ClientSecret string
	// TrustedProxies are the reverse proxies whose X-Forwarded-For header identifies
	// clients for logs and rate limits. Empty means clients connect directly.
	TrustedProxies []netip.Prefix
	// PvPXPMultiplier scales the XP for defeating a monster in a casual duel relative to
	// a wild or trainer battle. Zero disables duel XP.
	PvPXPMultiplier float64
	Streak          game.StreakRules
	// Endpoint and UserURL default to Discord's; tests point them at a fake Discord.
	Endpoint oauth2.Endpoint
	UserURL  string
	// Logger receives the server's logs; nil means slog.Default().
	Logger *slog.Logger
	// Landing maps the sign-in page's artwork and screenshot file names to their URLs.
	Landing map[string]string
	// ClientBuild is the build of the embedded game client; a page running any other build
	// is told to reload. Empty skips the check.
	ClientBuild string
}

// DefaultPvPXPMultiplier gives half the XP of an equivalent wild or trainer battle.
const DefaultPvPXPMultiplier = 0.5

// ConfigFromEnv reads PUBLIC_URL, DISCORD_CLIENT_ID and DISCORD_CLIENT_SECRET, and
// optionally TRUSTED_PROXY, PVP_XP_MULTIPLIER and the gameplay streak settings.
// DISCORD_URL optionally replaces https://discord.com for end-to-end tests with a fake Discord.
func ConfigFromEnv(getenv func(string) string) (Config, error) {
	c := Config{
		PublicURL:       strings.TrimSuffix(strings.TrimSpace(getenv("PUBLIC_URL")), "/"),
		ClientID:        strings.TrimSpace(getenv("DISCORD_CLIENT_ID")),
		ClientSecret:    strings.TrimSpace(getenv("DISCORD_CLIENT_SECRET")),
		PvPXPMultiplier: DefaultPvPXPMultiplier,
		Streak:          defaultStreakRules(),
	}
	var problems []error
	if raw := strings.TrimSpace(getenv("PVP_XP_MULTIPLIER")); raw != "" {
		n, err := strconv.ParseFloat(raw, 64)
		if err != nil || !(n >= 0 && n <= 1) {
			problems = append(problems, fmt.Errorf("PVP_XP_MULTIPLIER %q must be a number from 0 (no duel XP) to 1 (same as other battles)", raw))
		}
		c.PvPXPMultiplier = n
	}
	for _, field := range []struct {
		key string
		dst *int
		min int
	}{
		{"STREAK_SNARE_DAY", &c.Streak.SnareDay, 2},
		{"STREAK_XP_DAY", &c.Streak.XPDay, 2},
	} {
		if raw := strings.TrimSpace(getenv(field.key)); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < field.min {
				problems = append(problems, fmt.Errorf("%s %q must be an integer of at least %d", field.key, raw, field.min))
			} else {
				*field.dst = n
			}
		}
	}
	if c.Streak.XPDay < c.Streak.SnareDay {
		problems = append(problems, errors.New("STREAK_XP_DAY must be at least STREAK_SNARE_DAY"))
	}
	if raw := strings.TrimSpace(getenv("STREAK_XP_MULTIPLIER")); raw != "" {
		n, err := strconv.ParseFloat(raw, 64)
		if err != nil || !(n >= 1 && n <= 10) {
			problems = append(problems, fmt.Errorf("STREAK_XP_MULTIPLIER %q must be a number from 1 to 10", raw))
		} else {
			c.Streak.XPMultiplier = n
		}
	}
	if raw := getenv("TRUSTED_PROXY"); raw != "" {
		var err error
		if c.TrustedProxies, err = ParseTrustedProxies(raw); err != nil {
			problems = append(problems, fmt.Errorf("TRUSTED_PROXY: %w; list the reverse proxy's IP addresses or CIDR ranges, separated by commas", err))
		}
	}
	if c.PublicURL == "" {
		problems = append(problems, errors.New("PUBLIC_URL is required, for example http://192.168.1.20 or https://game.example.org"))
	} else if err := ValidOrigin(c.PublicURL); err != nil {
		problems = append(problems, fmt.Errorf("PUBLIC_URL %q: %w", c.PublicURL, err))
	}
	if c.ClientID == "" {
		problems = append(problems, errors.New("DISCORD_CLIENT_ID is required; copy it from the Discord application's OAuth2 page"))
	} else if !snowflake(c.ClientID) {
		problems = append(problems, fmt.Errorf("DISCORD_CLIENT_ID %q must be the numeric application ID", c.ClientID))
	}
	if c.ClientSecret == "" {
		problems = append(problems, errors.New("DISCORD_CLIENT_SECRET is required; reset and copy it from the Discord application's OAuth2 page"))
	}
	if base := strings.TrimSuffix(strings.TrimSpace(getenv("DISCORD_URL")), "/"); base != "" {
		if err := ValidOrigin(base); err != nil {
			problems = append(problems, fmt.Errorf("DISCORD_URL %q: %w", base, err))
		}
		c.Endpoint = oauth2.Endpoint{AuthURL: base + "/oauth2/authorize", TokenURL: base + "/api/oauth2/token"}
		c.UserURL = base + "/api/users/@me"
	}
	return c, errors.Join(problems...)
}

// RedirectURL is the exact callback to register with Discord.
func (c Config) RedirectURL() string { return c.PublicURL + "/auth/discord/callback" }

func snowflake(s string) bool {
	if len(s) == 0 || len(s) > 20 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

type attempt struct {
	verifier string
	expires  time.Time
	// link is the guest session that started the sign-in to link Discord to guest.
	link  []byte
	guest int64
}

// choice is a guest's verified Discord account that already has another player, waiting
// for the guest to choose which to play.
type choice struct {
	session      []byte
	guest, owner int64
	who          storage.Identity
	expires      time.Time
}

//go:embed login.html
var loginHTML string

var loginPage = template.Must(template.New("login").Parse(loginHTML))

//go:embed conflict.html
var conflictHTML string

var conflictPage = template.Must(template.New("conflict").Funcs(template.FuncMap{
	"date": func(ms int64) string {
		if ms == 0 {
			return "never"
		}
		return time.UnixMilli(ms).UTC().Format("Jan 2, 2006")
	},
}).Parse(conflictHTML))

// minOnline is the fewest connected players the sign-in page mentions; below it the
// page says nothing rather than advertise an empty world.
const minOnline = 3

type loginData struct {
	// Play starts or resumes a guest game; Login signs in with Discord.
	Play, Login, Error string
	// Guest is whether Error came from starting a guest game rather than signing in.
	Guest bool
	// Online is the connected player count at render time, zero when below minOnline.
	Online int64
	Art    map[string]string
	// Species is how many monsters there are to catch.
	Species int
	// Home and Preview are the absolute URLs of the page and its link preview image, which
	// link previews need, built from PUBLIC_URL rather than from any request header.
	Home, Preview string
}

func (s *Server) loginPage(w http.ResponseWriter, status int, problem string) {
	s.landingPage(w, status, loginData{Error: problem})
}

func (s *Server) landingPage(w http.ResponseWriter, status int, data loginData) {
	pageHeaders(w)
	w.WriteHeader(status)
	data.Play, data.Login, data.Art, data.Species = s.origin+"/auth/guest", s.origin+"/auth/discord/login", s.landing, len(game.Dex)
	data.Home, data.Preview = s.origin+"/", s.origin+ogImage
	if n := s.connected.Load(); n >= minOnline {
		data.Online = n
	}
	if err := loginPage.Execute(w, data); err != nil {
		s.log.Error("render login page", "err", err)
	}
}

// pageHeaders are the server-rendered pages' headers. Their only forms post to Lowtide.
func pageHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// no-store keeps the player count and sign-in state from ever being served stale.
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src 'self'; media-src 'self'; font-src 'self'; form-action 'self'; base-uri 'none'")
}

func (s *Server) cookie(name, value, path string, maxAge int) *http.Cookie {
	return &http.Cookie{Name: name, Value: value, Path: path, MaxAge: maxAge, HttpOnly: true,
		Secure: s.secure, SameSite: http.SameSiteLaxMode}
}

// allow rate-limits starting a sign-in per client. Callbacks need no limit: each
// consumes a single-use attempt that this limit already bounds.
func (s *Server) allow(w http.ResponseWriter, r *http.Request) bool {
	host := s.clientIP(r)
	s.authMu.Lock()
	if len(s.limits) >= 4096 {
		clear(s.limits)
	}
	l := s.limits[host]
	if l == nil {
		l = rate.NewLimiter(s.authRate, 10)
		s.limits[host] = l
	}
	ok := l.Allow()
	s.authMu.Unlock()
	if !ok {
		w.Header().Set("Retry-After", "10")
		s.loginPage(w, http.StatusTooManyRequests, "Too many sign-in attempts. Wait a few seconds and try again.")
	}
	return ok
}

// discordLogin starts signing in with Discord. A guest's browser links Discord to its
// guest instead, so signing in never leaves a guest's progress behind unasked.
func (s *Server) discordLogin(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r) {
		return
	}
	found, err := s.authenticate(r)
	if err != nil {
		s.log.Error("load session", "err", err)
		s.loginPage(w, http.StatusInternalServerError, "Lowtide couldn't check your sign-in. Try again.")
		return
	}
	state, verifier, now := rand.Text(), oauth2.GenerateVerifier(), time.Now()
	a := attempt{verifier: verifier, expires: now.Add(attemptLifetime)}
	if found != nil && found.Guest {
		a.link, a.guest = found.hash, found.PlayerID
	}
	s.authMu.Lock()
	for k, a := range s.attempts {
		if now.After(a.expires) {
			delete(s.attempts, k)
		}
	}
	full := len(s.attempts) >= maxAttempts
	if !full {
		s.attempts[state] = a
	}
	s.authMu.Unlock()
	if full {
		s.loginPage(w, http.StatusServiceUnavailable, "Too many people are signing in right now. Try again in a minute.")
		return
	}
	// The state is bound to this browser so a sign-in started elsewhere can't be completed here.
	http.SetCookie(w, s.cookie(attemptCookie, state, "/auth/discord/", int(attemptLifetime/time.Second)))
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, s.oauth.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier)), http.StatusFound)
}

type discordUser struct {
	ID         string `json:"id"`
	Username   string `json:"username"`
	GlobalName string `json:"global_name"`
}

func (s *Server) discordCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	state := q.Get("state")
	http.SetCookie(w, s.cookie(attemptCookie, "", "/auth/discord/", -1))
	s.authMu.Lock()
	a, found := s.attempts[state]
	delete(s.attempts, state)
	s.authMu.Unlock()
	bound, err := r.Cookie(attemptCookie)
	if state == "" || !found || time.Now().After(a.expires) || err != nil ||
		subtle.ConstantTimeCompare([]byte(bound.Value), []byte(state)) != 1 {
		s.loginPage(w, http.StatusBadRequest, "This sign-in link expired or was already used.")
		return
	}
	if problem := q.Get("error"); problem != "" {
		message := "Discord didn't approve the sign-in."
		if problem == "access_denied" {
			message = "You cancelled signing in with Discord."
		}
		s.loginPage(w, http.StatusUnauthorized, message)
		return
	}
	code := q.Get("code")
	if code == "" {
		s.loginPage(w, http.StatusBadRequest, "Discord didn't send a sign-in code.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	user, err := s.identify(context.WithValue(ctx, oauth2.HTTPClient, s.client), code, a.verifier)
	if err != nil {
		s.log.Warn("Discord sign-in failed", "ip", s.clientIP(r), "err", err)
		s.loginPage(w, http.StatusBadGateway, "Lowtide couldn't confirm your Discord account. Discord may be busy.")
		return
	}
	discordName := user.Username
	if user.GlobalName != "" && user.GlobalName != user.Username {
		discordName = user.GlobalName + " (@" + user.Username + ")"
	}
	who := storage.Identity{ID: user.ID, Name: displayName(discordName, 48), Username: user.Username, DisplayName: user.GlobalName}
	if a.link != nil {
		s.linkGuest(w, r, a, who)
		return
	}
	s.signIn(w, r, who)
}

// signIn starts a session for the player with the Discord account, creating one if needed,
// in place of the browser's current session.
func (s *Server) signIn(w http.ResponseWriter, r *http.Request, who storage.Identity) {
	raw, hash := newToken()
	id, err := s.db.Login(who, hash, time.Now().Add(sessionLifetime))
	if err != nil {
		s.log.Error("sign in Discord user", "discord_user", who.ID, "err", err)
		s.loginPage(w, http.StatusInternalServerError, "Lowtide couldn't open your save. Try again.")
		return
	}
	// A new token on every sign-in prevents session fixation; the browser's old one is revoked.
	if old := tokenHash(r); old != nil {
		if err := s.db.Revoke(old); err != nil {
			s.log.Error("revoke replaced session", "err", err)
		}
		s.disconnect(func(c *peer) bool { return subtle.ConstantTimeCompare(c.session, old) == 1 })
	}
	http.SetCookie(w, s.cookie(cookieName, hex.EncodeToString(raw), "/", int(sessionLifetime/time.Second)))
	s.log.Info("player signed in", "player_id", id, "account", "discord", "ip", s.clientIP(r))
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, s.origin+"/", http.StatusSeeOther)
}

// newToken returns a new session token and the hash the database stores.
func newToken() (raw, hash []byte) {
	raw = make([]byte, 32)
	rand.Read(raw)
	sum := sha256.Sum256(raw)
	return raw, sum[:]
}

// playAsGuest resumes the browser's session or creates a guest player with a new one.
// Guests are ordinary players without Discord; only the session cookie identifies them.
func (s *Server) playAsGuest(w http.ResponseWriter, r *http.Request) {
	if !s.checkOrigin(r) {
		http.Error(w, "Origin not allowed", http.StatusForbidden)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	found, err := s.authenticate(r)
	if err != nil {
		s.log.Error("load session", "err", err)
		s.landingPage(w, http.StatusInternalServerError, loginData{Error: "Lowtide couldn't check your session. Try again.", Guest: true})
		return
	}
	if found != nil {
		http.Redirect(w, r, s.origin+"/", http.StatusSeeOther)
		return
	}
	if !s.allowGuest(r) {
		w.Header().Set("Retry-After", "60")
		s.landingPage(w, http.StatusTooManyRequests, loginData{Error: "Too many new games are starting right now. Wait a minute and try again, or sign in with Discord.", Guest: true})
		return
	}
	raw, hash := newToken()
	id, err := s.db.CreateGuest(hash, time.Now().Add(guestSessionLifetime))
	if err != nil {
		s.log.Error("create guest", "err", err)
		s.landingPage(w, http.StatusInternalServerError, loginData{Error: "Lowtide couldn't create your rider. Try again.", Guest: true})
		return
	}
	http.SetCookie(w, s.cookie(cookieName, hex.EncodeToString(raw), "/", int(guestSessionLifetime/time.Second)))
	s.log.Info("guest created", "player_id", id, "account", "guest", "ip", s.clientIP(r))
	http.Redirect(w, r, s.origin+"/", http.StatusSeeOther)
}

// allowGuest rate-limits creating guests per client and overall, which bounds how fast
// anyone can grow the database.
func (s *Server) allowGuest(r *http.Request) bool {
	host := s.clientIP(r)
	s.authMu.Lock()
	defer s.authMu.Unlock()
	if len(s.guestLimits) >= 4096 {
		clear(s.guestLimits)
	}
	l := s.guestLimits[host]
	if l == nil {
		l = rate.NewLimiter(s.guestRate, guestBurst)
		s.guestLimits[host] = l
	}
	// The overall limit is only spent by clients within their own.
	return l.Tokens() >= 1 && s.guestLimit.Allow() && l.Allow()
}

// linkGuest links the Discord account to the guest that started linking, in this browser,
// or asks which player to continue as if the account already has one.
func (s *Server) linkGuest(w http.ResponseWriter, r *http.Request, a attempt, who storage.Identity) {
	ip := s.clientIP(r)
	// The guest's session must still be this browser's: a link finished elsewhere, or after
	// the browser changed sessions, could attach the account to someone else's rider.
	if current := tokenHash(r); current == nil || subtle.ConstantTimeCompare(current, a.link) != 1 {
		s.log.Warn("Discord link rejected", "player_id", a.guest, "ip", ip, "reason", "session changed")
		s.loginPage(w, http.StatusBadRequest, "This browser's session changed while linking Discord. Play again and link from Settings, then Account.")
		return
	}
	raw, hash := newToken()
	owner, err := s.db.LinkGuest(a.guest, a.link, who, hash, time.Now().Add(sessionLifetime))
	switch {
	case errors.Is(err, storage.ErrSessionEnded):
		s.loginPage(w, http.StatusBadRequest, "Your guest session ended before Discord was linked.")
		return
	case errors.Is(err, storage.ErrLinked):
		// Another tab linked this rider first.
		http.Redirect(w, r, s.origin+"/", http.StatusSeeOther)
		return
	case err != nil:
		s.log.Error("link Discord", "player_id", a.guest, "discord_user", who.ID, "err", err)
		s.loginPage(w, http.StatusInternalServerError, "Lowtide couldn't link your Discord account. Try again.")
		return
	case owner != 0:
		s.conflict(w, r, choice{session: a.link, guest: a.guest, owner: owner, who: who})
		return
	}
	s.disconnect(func(c *peer) bool { return subtle.ConstantTimeCompare(c.session, a.link) == 1 })
	http.SetCookie(w, s.cookie(cookieName, hex.EncodeToString(raw), "/", int(sessionLifetime/time.Second)))
	s.log.Info("guest linked Discord", "player_id", a.guest, "account", "discord", "ip", ip)
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, s.origin+"/", http.StatusSeeOther)
}

type conflictData struct {
	Guest, Owner storage.Summary
	Discord      string
	Choose       string
}

// conflict shows the guest and the player that already has the Discord account, and keeps
// the verified account for a short while for the guest to choose one. Nothing changes
// until it does, and the two are never merged.
func (s *Server) conflict(w http.ResponseWriter, r *http.Request, c choice) {
	guest, err := s.db.Summary(c.guest)
	var owner storage.Summary
	if err == nil {
		owner, err = s.db.Summary(c.owner)
	}
	if err != nil {
		s.log.Error("load linking conflict", "player_id", c.guest, "err", err)
		s.loginPage(w, http.StatusInternalServerError, "Lowtide couldn't load your accounts. Try again.")
		return
	}
	token, now := rand.Text(), time.Now()
	c.expires = now.Add(attemptLifetime)
	s.authMu.Lock()
	for k, p := range s.choices {
		if now.After(p.expires) {
			delete(s.choices, k)
		}
	}
	full := len(s.choices) >= maxAttempts
	if !full {
		s.choices[token] = c
	}
	s.authMu.Unlock()
	if full {
		s.loginPage(w, http.StatusServiceUnavailable, "Too many people are linking Discord right now. Try again in a minute.")
		return
	}
	s.log.Info("Discord link conflict", "player_id", c.guest, "owner_id", c.owner, "ip", s.clientIP(r))
	http.SetCookie(w, s.cookie(choiceCookie, token, "/auth/discord/", int(attemptLifetime/time.Second)))
	pageHeaders(w)
	w.WriteHeader(http.StatusOK)
	data := conflictData{Guest: guest, Owner: owner, Discord: c.who.Name, Choose: s.origin + "/auth/discord/choose"}
	if err := conflictPage.Execute(w, data); err != nil {
		s.log.Error("render conflict page", "err", err)
	}
}

// choose continues as the guest or as the Discord account's player, as the guest chose.
// The choice is single-use and only counts from the browser and session that linked.
func (s *Server) choose(w http.ResponseWriter, r *http.Request) {
	if !s.checkOrigin(r) {
		http.Error(w, "Origin not allowed", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	pick := r.PostFormValue("account")
	http.SetCookie(w, s.cookie(choiceCookie, "", "/auth/discord/", -1))
	var c choice
	var pending bool
	if token, err := r.Cookie(choiceCookie); err == nil {
		s.authMu.Lock()
		c, pending = s.choices[token.Value]
		delete(s.choices, token.Value)
		s.authMu.Unlock()
	}
	found, err := s.authenticate(r)
	if err != nil {
		s.log.Error("load session", "err", err)
		s.loginPage(w, http.StatusInternalServerError, "Lowtide couldn't check your sign-in. Try again.")
		return
	}
	if !pending || time.Now().After(c.expires) || found == nil || found.PlayerID != c.guest ||
		subtle.ConstantTimeCompare(found.hash, c.session) != 1 {
		s.loginPage(w, http.StatusBadRequest, "This choice expired or was already made. Nothing was changed.")
		return
	}
	switch pick {
	case "discord":
		s.signIn(w, r, c.who)
	case "guest":
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, s.origin+"/", http.StatusSeeOther)
	default:
		s.loginPage(w, http.StatusBadRequest, "Choose which rider to continue with. Nothing was changed.")
	}
}

// identify exchanges the code and asks Discord who signed in. The access token is
// discarded afterwards; Lowtide only needs the account's identity.
func (s *Server) identify(ctx context.Context, code, verifier string) (discordUser, error) {
	var u discordUser
	token, err := s.oauth.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		var re *oauth2.RetrieveError
		if errors.As(err, &re) && re.Response != nil {
			// Only the status and error code; the response body is not logged.
			return u, fmt.Errorf("token exchange: HTTP %d %s", re.Response.StatusCode, re.ErrorCode)
		}
		return u, fmt.Errorf("token exchange: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.userURL, nil)
	if err != nil {
		return u, err
	}
	token.SetAuthHeader(req)
	resp, err := s.client.Do(req)
	if err != nil {
		return u, fmt.Errorf("user lookup: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return u, fmt.Errorf("user lookup: HTTP %d", resp.StatusCode)
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&u); err != nil {
		return u, fmt.Errorf("user lookup: %w", err)
	}
	if !snowflake(u.ID) {
		return u, errors.New("user lookup: Discord returned no valid user ID")
	}
	return u, nil
}

// displayName keeps characters the game's fonts can draw, collapses spacing and
// limits the length. Names are cosmetic and never used to identify players.
func displayName(s string, limit int) string {
	var b strings.Builder
	n, space := 0, false
	for _, r := range s {
		if unicode.IsSpace(r) {
			space = n > 0
			continue
		}
		if r < 0x21 || r > 0x7e && r < 0xa1 || r > 0xff {
			continue
		}
		if space {
			if n+1 >= limit {
				break
			}
			b.WriteByte(' ')
			n++
			space = false
		}
		if n >= limit {
			break
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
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

type sessionKey struct{}

type session struct {
	storage.Session
	hash []byte
}

// authenticate returns the request's valid session, or nil without one.
func (s *Server) authenticate(r *http.Request) (*session, error) {
	hash := tokenHash(r)
	if hash == nil {
		return nil, nil
	}
	found, err := s.db.Session(hash, time.Now())
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &session{found, hash}, nil
}

// requireSession rejects requests without a valid session before they reach gameplay.
func (s *Server) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		found, err := s.authenticate(r)
		if err != nil {
			s.log.Error("load session", "err", err)
			http.Error(w, "Could not load session", http.StatusInternalServerError)
			return
		}
		if found == nil {
			if r.URL.Path == "/play" {
				s.log.Info("rejected game connection", "ip", s.clientIP(r), "reason", "not signed in")
			}
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "Sign in required", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), sessionKey{}, found)))
	})
}

func sessionFrom(r *http.Request) *session { return r.Context().Value(sessionKey{}).(*session) }

// home serves the game to signed-in players and the sign-in page to everyone else.
func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	found, err := s.authenticate(r)
	if err != nil {
		s.log.Error("load session", "err", err)
		s.loginPage(w, http.StatusInternalServerError, "Lowtide couldn't check your sign-in. Try again.")
		return
	}
	if found == nil || s.static == nil {
		s.loginPage(w, http.StatusOK, "")
		return
	}
	// A guest who keeps playing keeps its session; only inactivity ends a guest.
	now := time.Now()
	if found.Guest && found.Expires.Sub(now) < guestSessionLifetime/2 {
		if err := s.db.RenewSession(found.hash, now, now.Add(guestSessionLifetime)); err != nil {
			s.log.Error("renew guest session", "player_id", found.PlayerID, "err", err)
		} else if c, err := r.Cookie(cookieName); err == nil {
			http.SetCookie(w, s.cookie(cookieName, c.Value, "/", int(guestSessionLifetime/time.Second)))
		}
	}
	s.static.ServeHTTP(w, r)
}

func (s *Server) sessionInfo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.build != "" && !r.URL.Query().Has("build") {
		// Clients from before builds were named don't understand UpdateRequired, but they
		// do return to "/" when signed out, which loads the current client.
		http.Error(w, "this page is out of date", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	found := sessionFrom(r)
	json.NewEncoder(w).Encode(struct {
		Discord string `json:"discord"`
		Guest   bool   `json:"guest"`
	}{found.DiscordName, found.Guest})
}

// logout revokes the browser's session and closes the game connection that used it.
// Progress is saved as the connection closes; the player itself is never removed.
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if !s.checkOrigin(r) {
		http.Error(w, "Origin not allowed", http.StatusForbidden)
		return
	}
	if hash := tokenHash(r); hash != nil {
		if err := s.db.Revoke(hash); err != nil {
			s.log.Error("revoke session", "err", err)
			http.Error(w, "Could not sign out", http.StatusInternalServerError)
			return
		}
		s.disconnect(func(c *peer) bool { return subtle.ConstantTimeCompare(c.session, hash) == 1 })
	}
	http.SetCookie(w, s.cookie(cookieName, "", "/", -1))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// disconnect closes matching game connections and waits until each has saved.
func (s *Server) disconnect(match func(*peer) bool) {
	s.mu.Lock()
	var closing []*peer
	for _, c := range s.peers {
		if match(c) {
			closing = append(closing, c)
		}
	}
	s.mu.Unlock()
	for _, c := range closing {
		c.cancel()
		<-c.done
	}
}

func newOAuth(c Config) oauth2.Config {
	endpoint := c.Endpoint
	if endpoint.AuthURL == "" {
		endpoint = endpoints.Discord
	}
	// Discord accepts the client secret in the token request's Basic auth header.
	endpoint.AuthStyle = oauth2.AuthStyleInHeader
	return oauth2.Config{ClientID: c.ClientID, ClientSecret: c.ClientSecret, Endpoint: endpoint,
		RedirectURL: c.RedirectURL(), Scopes: []string{"identify"}}
}
