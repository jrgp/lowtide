package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"
	"golang.org/x/time/rate"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
	"lowtide/internal/storage"
)

const (
	testClientID = "1234567890"
	testSecret   = "shh-secret"
)

// fakeDiscord implements the parts of Discord's OAuth2 and user API that Lowtide uses,
// and checks the client credentials, redirect URI, single-use codes and PKCE verifier.
type fakeDiscord struct {
	*httptest.Server
	t        *testing.T
	mu       sync.Mutex
	redirect string
	codes    map[string]grant
	tokens   map[string]discordUser
	failing  bool
}

type grant struct {
	user      discordUser
	challenge string
}

func newFakeDiscord(t *testing.T) *fakeDiscord {
	d := &fakeDiscord{t: t, codes: map[string]grant{}, tokens: map[string]discordUser{}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/oauth2/token", func(w http.ResponseWriter, r *http.Request) {
		id, secret, ok := r.BasicAuth()
		d.mu.Lock()
		defer d.mu.Unlock()
		g, found := d.codes[r.FormValue("code")]
		delete(d.codes, r.FormValue("code"))
		sum := sha256.Sum256([]byte(r.FormValue("code_verifier")))
		switch {
		case d.failing:
			http.Error(w, `{"error":"server_error"}`, http.StatusInternalServerError)
		case !ok || id != testClientID || secret != testSecret:
			http.Error(w, `{"error":"invalid_client"}`, http.StatusUnauthorized)
		case !found || r.FormValue("grant_type") != "authorization_code" || r.FormValue("redirect_uri") != d.redirect ||
			base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"error":"invalid_grant"}`)
		default:
			token := rand.Text()
			d.tokens[token] = g.user
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{"access_token": token, "token_type": "Bearer", "expires_in": 604800, "refresh_token": rand.Text(), "scope": "identify"})
		}
	})
	mux.HandleFunc("GET /api/users/@me", func(w http.ResponseWriter, r *http.Request) {
		d.mu.Lock()
		u, ok := d.tokens[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
		d.mu.Unlock()
		if !ok {
			http.Error(w, `{"message":"401: Unauthorized"}`, http.StatusUnauthorized)
			return
		}
		json.NewEncoder(w).Encode(u)
	})
	d.Server = httptest.NewServer(mux)
	t.Cleanup(d.Close)
	return d
}

// approve plays the user's part on Discord's consent page and returns the authorization code.
func (d *fakeDiscord) approve(authorize string, u discordUser) (code, state string) {
	d.t.Helper()
	loc, err := url.Parse(authorize)
	require.NoError(d.t, err)
	q := loc.Query()
	require.Equal(d.t, d.URL+"/oauth2/authorize", loc.Scheme+"://"+loc.Host+loc.Path)
	assert.Equal(d.t, testClientID, q.Get("client_id"))
	assert.Equal(d.t, "code", q.Get("response_type"))
	assert.Equal(d.t, "identify", q.Get("scope"))
	assert.Equal(d.t, "S256", q.Get("code_challenge_method"))
	assert.Equal(d.t, d.redirect, q.Get("redirect_uri"))
	require.NotEmpty(d.t, q.Get("state"))
	code = rand.Text()
	d.mu.Lock()
	d.codes[code] = grant{u, q.Get("code_challenge")}
	d.mu.Unlock()
	return code, q.Get("state")
}

// world is a running Lowtide server with a temporary database and a fake Discord.
type world struct {
	t       *testing.T
	url     string
	s       *Server
	db      *storage.DB
	discord *fakeDiscord
	stop    func()
	logs    *logBuffer
	// forwardedFor, when set, is sent as X-Forwarded-For as if a reverse proxy relayed every request.
	forwardedFor string
}

// logBuffer collects a test world's logs.
type logBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// logged decodes every JSON log line, failing on any other output, and returns the
// attributes of the events with the message, without their time.
func (b *logBuffer) logged(t *testing.T, msg string) []map[string]any {
	t.Helper()
	var events []map[string]any
	for line := range strings.Lines(b.String()) {
		var e map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &e), line)
		require.Contains(t, e, "time")
		delete(e, "time")
		if e["msg"] == msg {
			events = append(events, e)
		}
	}
	return events
}

// event is an INFO event as logged decodes it.
func event(t *testing.T, msg string, attrs ...any) map[string]any {
	t.Helper()
	e := map[string]any{"level": "INFO", "msg": msg}
	for i := 0; i < len(attrs); i += 2 {
		e[attrs[i].(string)] = attrs[i+1]
	}
	raw, err := json.Marshal(e)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &e))
	return e
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// gameFiles stands in for the embedded web client.
var gameFiles = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "game file "+r.URL.Path) })

func startWorld(t *testing.T, path string, discord *fakeDiscord) *world {
	t.Helper()
	db, err := storage.Open(path)
	require.NoError(t, err)
	ts := httptest.NewUnstartedServer(nil)
	w := &world{t: t, url: "http://" + ts.Listener.Addr().String(), db: db, discord: discord, logs: &logBuffer{}}
	discord.redirect = w.url + "/auth/discord/callback"
	w.s = New(db, gameFiles, Config{PublicURL: w.url, ClientID: testClientID, ClientSecret: testSecret,
		Endpoint: oauth2.Endpoint{AuthURL: discord.URL + "/oauth2/authorize", TokenURL: discord.URL + "/api/oauth2/token"},
		UserURL:  discord.URL + "/api/users/@me", PvPXPMultiplier: DefaultPvPXPMultiplier,
		Logger: slog.New(slog.NewJSONHandler(w.logs, nil))})
	w.s.authRate = rate.Inf
	w.s.guestRate, w.s.guestLimit = rate.Inf, rate.NewLimiter(rate.Inf, 0)
	// Trainers stand at home unless a test sets them walking.
	w.s.crowd = game.NewCrowd(time.Now().Add(time.Hour))
	ts.Config.Handler = w.s.Handler()
	ts.Start()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.s.Run(ctx); close(done) }()
	var once sync.Once
	w.stop = func() { once.Do(func() { cancel(); <-done; ts.Close(); db.Close() }) }
	t.Cleanup(w.stop)
	return w
}

func newWorld(t *testing.T) *world {
	return startWorld(t, filepath.Join(t.TempDir(), "world.db"), newFakeDiscord(t))
}

func (w *world) do(method, path string, cookies ...*http.Cookie) *http.Response {
	w.t.Helper()
	req, err := http.NewRequest(method, w.url+path, nil)
	require.NoError(w.t, err)
	if method == http.MethodPost {
		req.Header.Set("Origin", w.url)
	}
	if w.forwardedFor != "" {
		req.Header.Set("X-Forwarded-For", w.forwardedFor)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	require.NoError(w.t, err)
	w.t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func body(t *testing.T, resp *http.Response) string {
	t.Helper()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return string(raw)
}

func cookie(resp *http.Response, name string) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// begin starts a sign-in and returns Discord's authorization URL and the browser's attempt cookie.
func (w *world) begin() (string, *http.Cookie) {
	w.t.Helper()
	resp := w.do(http.MethodGet, "/auth/discord/login")
	require.Equal(w.t, http.StatusFound, resp.StatusCode)
	attempt := cookie(resp, attemptCookie)
	require.NotNil(w.t, attempt)
	return resp.Header.Get("Location"), attempt
}

func (w *world) callback(query url.Values, cookies ...*http.Cookie) *http.Response {
	w.t.Helper()
	return w.do(http.MethodGet, "/auth/discord/callback?"+query.Encode(), cookies...)
}

// login completes the whole Discord sign-in and returns the session cookie.
func (w *world) login(u discordUser) *http.Cookie {
	w.t.Helper()
	authorize, attempt := w.begin()
	code, state := w.discord.approve(authorize, u)
	resp := w.callback(url.Values{"code": {code}, "state": {state}}, attempt)
	require.Equal(w.t, http.StatusSeeOther, resp.StatusCode, body(w.t, resp))
	assert.Equal(w.t, w.url+"/", resp.Header.Get("Location"))
	session := cookie(resp, cookieName)
	require.NotNil(w.t, session)
	return session
}

func (w *world) dial(c *http.Cookie) *websocket.Conn {
	w.t.Helper()
	h := http.Header{}
	if w.forwardedFor != "" {
		h.Set("X-Forwarded-For", w.forwardedFor)
	}
	return dialHeader(w.t, w.url, c, h)
}

func (w *world) dialStatus(c *http.Cookie) int {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	h := http.Header{"Origin": {w.url}}
	if w.forwardedFor != "" {
		h.Set("X-Forwarded-For", w.forwardedFor)
	}
	if c != nil {
		h.Set("Cookie", c.Name+"="+c.Value)
	}
	conn, resp, err := websocket.Dial(ctx, "ws"+w.url[4:]+"/play", &websocket.DialOptions{HTTPHeader: h})
	if err == nil {
		conn.CloseNow()
		return http.StatusSwitchingProtocols
	}
	require.NotNil(w.t, resp, "dial error: %v", err)
	return resp.StatusCode
}

var (
	ana = discordUser{ID: "80351110224678912", Username: "ana", GlobalName: "Ana Lopez"}
	ben = discordUser{ID: "80351110224678913", Username: "ben"}
)

func TestSignInPageShowsOnlineCountFromThreePlayers(t *testing.T) {
	w := newWorld(t)
	for _, n := range []int64{0, 1, 2, 3, 12} {
		w.s.connected.Store(n)
		html := body(t, w.do(http.MethodGet, "/"))
		require.Contains(t, html, "Sign in with Discord")
		if n < 3 {
			assert.NotContains(t, html, "online</p>", "%d players", n)
			assert.NotContains(t, html, `class="online"`, "%d players", n)
		} else {
			assert.Contains(t, html, fmt.Sprintf(`<p class="online">%d players online</p>`, n))
		}
	}
	w.s.connected.Store(0)
}

func TestSignedOutVisitorsOnlyReachTheSignInPage(t *testing.T) {
	w := newWorld(t)
	page := w.do(http.MethodGet, "/")
	require.Equal(t, http.StatusOK, page.StatusCode)
	html := body(t, page)
	assert.Contains(t, html, "Sign in with Discord")
	assert.Contains(t, html, `href="`+w.url+`/auth/discord/login"`)
	assert.NotContains(t, html, "game file")
	assert.Equal(t, "no-store", page.Header.Get("Cache-Control"))
	assert.Contains(t, html, `<video controls playsinline muted preload="none"`, "the trailer downloads only once played")
	assert.NotContains(t, html, "autoplay")
	assert.Contains(t, page.Header.Get("Content-Security-Policy"), "media-src 'self'", "the policy allows the trailer")
	for _, path := range []string{"/game.wasm", "/wasm_exec.js", "/boot.js", "/index.html", "/assets/terrain.png", "/assets/sprites/terrain.png", "/auth/session"} {
		assert.Equal(t, http.StatusUnauthorized, w.do(http.MethodGet, path).StatusCode, path)
	}
	assert.Equal(t, http.StatusOK, w.do(http.MethodGet, "/fonts/Galmuri11.ttf").StatusCode, "sign-in page fonts are public")
	assert.Equal(t, "game file /credits.html", body(t, w.do(http.MethodGet, "/credits")), "artwork credits are public")
	assert.Equal(t, "game file /docs.html", body(t, w.do(http.MethodGet, "/docs")), "the player guide is public")
	assert.Equal(t, "game file /guide-images/guide-atlas.png", body(t, w.do(http.MethodGet, "/guide-images/guide-atlas.png")), "guide screenshots are public")
	assert.Equal(t, http.StatusUnauthorized, w.do(http.MethodGet, "/guide-images/logo.png").StatusCode)
	assert.Equal(t, "game file /assets/beast-12.png", body(t, w.do(http.MethodGet, "/assets/beast-12.png")), "the guide's monster sprites are public")
	assert.Equal(t, "game file /assets/emblem-flying.png", body(t, w.do(http.MethodGet, "/assets/emblem-flying.png")), "the guide's type emblems are public")
	assert.Equal(t, "game file /landing/coast.0123abcd.png", body(t, w.do(http.MethodGet, "/landing/coast.0123abcd.png")), "the sign-in page's artwork is public")
	for _, path := range []string{"/game.0123abcd0123abcd.wasm", "/boot.0123abcd0123abcd.js", "/wasm_exec.0123abcd0123abcd.js", "/style.0123abcd0123abcd.css", "/assets/0123abcd/terrain.png"} {
		assert.Equal(t, "game file "+path, body(t, w.do(http.MethodGet, path)), "versioned game files are public, so a CDN can cache them")
	}
	assert.Contains(t, html, fmt.Sprintf("%d monsters to discover", len(game.Dex)), "the monster count comes from the game's content")
	assert.Contains(t, html, `href="/credits"`)
	assert.Contains(t, html, `href="/docs"`)
	assert.Contains(t, html, `href="https://github.com/jrgp/lowtide"`)
	assert.Contains(t, html, `href="/favicon.ico"`)
	for _, icon := range []string{"/favicon.ico", "/icon-192.png", "/apple-touch-icon.png"} {
		assert.Equal(t, "game file "+icon, body(t, w.do(http.MethodGet, icon)), "%s is public", icon)
	}
	assert.Equal(t, http.StatusUnauthorized, w.dialStatus(nil))
	assert.Equal(t, http.StatusUnauthorized, w.dialStatus(&http.Cookie{Name: cookieName, Value: strings.Repeat("ab", 32)}), "unknown token")

	session := w.login(ana)
	assert.Equal(t, "game file /", body(t, w.do(http.MethodGet, "/", session)))
	assert.Equal(t, http.StatusOK, w.do(http.MethodGet, "/game.wasm", session).StatusCode)
	for _, path := range []string{"/maps/atlas", "/maps/0"} {
		assert.Equal(t, "game file "+path, body(t, w.do(http.MethodGet, path, session)), "the client is built with the maps, so the server has no map routes")
	}
	info := w.do(http.MethodGet, "/auth/session", session)
	require.Equal(t, http.StatusOK, info.StatusCode)
	assert.JSONEq(t, `{"discord":"Ana Lopez (@ana)","guest":false}`, body(t, info))
}

func TestSignInPageHasLinkPreviews(t *testing.T) {
	w := newWorld(t)
	w.s.origin = "https://lowtide.example.org"
	w.s.landing = map[string]string{"og.png": "/landing/og.0123abcd.png"}
	req, err := http.NewRequest(http.MethodGet, w.url+"/", nil)
	require.NoError(t, err)
	req.Host = "attacker.example"
	req.Header.Set("User-Agent", "facebookexternalhit/1.1 (+http://www.facebook.com/externalhit_uatext.php)")
	page, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, page.StatusCode)
	html := body(t, page)
	image := "https://lowtide.example.org/landing/og.0123abcd.png"
	for _, tag := range []string{
		`<link rel="canonical" href="https://lowtide.example.org/">`,
		`<meta property="og:type" content="website">`,
		`<meta property="og:title" content="Lowtide">`,
		`<meta property="og:url" content="https://lowtide.example.org/">`,
		`<meta property="og:image" content="` + image + `">`,
		`<meta property="og:image:width" content="1200">`,
		`<meta property="og:image:height" content="630">`,
		`<meta property="og:image:alt" content="The Lowtide logo`,
		`<meta property="og:description" content="A free, open-source monster RPG. Play alone or with friends`,
		`<meta name="twitter:card" content="summary_large_image">`,
		`<meta name="twitter:image" content="` + image + `">`,
		`<meta name="twitter:image:alt" content="The Lowtide logo`,
	} {
		assert.Contains(t, html, tag)
	}
	assert.NotContains(t, html, "attacker.example", "preview URLs come from PUBLIC_URL, not the request")

	for _, path := range []string{"/", "/landing/og.0123abcd.png", "/fonts/Galmuri11.ttf", "/docs", "/favicon.ico"} {
		assert.Equal(t, http.StatusOK, w.do(http.MethodHead, path).StatusCode, "HEAD %s", path)
	}
	for _, path := range []string{"/game.wasm", "/assets/terrain.png", "/auth/session"} {
		assert.Equal(t, http.StatusUnauthorized, w.do(http.MethodHead, path).StatusCode, "HEAD %s", path)
	}
}

func TestSessionCookieAttributes(t *testing.T) {
	w := newWorld(t)
	_, attempt := w.begin()
	assert.True(t, attempt.HttpOnly)
	assert.Equal(t, "/auth/discord/", attempt.Path)
	session := w.login(ana)
	assert.True(t, session.HttpOnly, "JavaScript must not read the session")
	assert.False(t, session.Secure, "plain HTTP development")
	assert.Equal(t, http.SameSiteLaxMode, session.SameSite)
	assert.Equal(t, "/", session.Path)
	assert.Empty(t, session.Domain)
	assert.Equal(t, 30*24*3600, session.MaxAge)
	assert.Len(t, session.Value, 64)

	// Behind HTTPS the same flow marks both cookies Secure.
	discord := newFakeDiscord(t)
	discord.redirect = "https://game.example.org/auth/discord/callback"
	db, err := storage.Open(filepath.Join(t.TempDir(), "https.db"))
	require.NoError(t, err)
	defer db.Close()
	h := New(db, gameFiles, Config{PublicURL: "https://game.example.org", ClientID: testClientID, ClientSecret: testSecret,
		Endpoint: oauth2.Endpoint{AuthURL: discord.URL + "/oauth2/authorize", TokenURL: discord.URL + "/api/oauth2/token"},
		UserURL:  discord.URL + "/api/users/@me"}).Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/auth/discord/login", nil))
	require.Equal(t, http.StatusFound, rec.Code)
	attempt = cookie(rec.Result(), attemptCookie)
	assert.True(t, attempt.Secure)
	code, state := discord.approve(rec.Header().Get("Location"), ben)
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/auth/discord/callback?"+url.Values{"code": {code}, "state": {state}}.Encode(), nil)
	req.AddCookie(attempt)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Equal(t, http.StatusSeeOther, rec.Code, rec.Body.String())
	assert.Equal(t, "https://game.example.org/", rec.Header().Get("Location"), "redirects use PUBLIC_URL, never the Host header")
	secure := cookie(rec.Result(), cookieName)
	require.NotNil(t, secure)
	assert.True(t, secure.Secure)
	assert.True(t, secure.HttpOnly)
	assert.Equal(t, http.SameSiteLaxMode, secure.SameSite)
}

func TestOAuthStateIsBoundSingleUseAndShortLived(t *testing.T) {
	w := newWorld(t)
	noSession := func(resp *http.Response, status int, message string) {
		t.Helper()
		assert.Equal(t, status, resp.StatusCode)
		assert.Contains(t, body(t, resp), message)
		assert.Nil(t, cookie(resp, cookieName), "no session may be created")
	}
	used := "expired or was already used"

	authorize, bound := w.begin()
	code, state := w.discord.approve(authorize, ana)
	noSession(w.callback(url.Values{"code": {code}, "state": {state}}), http.StatusBadRequest, used)
	noSession(w.callback(url.Values{"code": {code}, "state": {state}}, bound), http.StatusBadRequest, used)

	authorize, bound = w.begin()
	code, _ = w.discord.approve(authorize, ana)
	noSession(w.callback(url.Values{"code": {code}, "state": {"forged"}}, bound), http.StatusBadRequest, used)

	authorize, bound = w.begin()
	code, state = w.discord.approve(authorize, ana)
	require.Equal(t, http.StatusSeeOther, w.callback(url.Values{"code": {code}, "state": {state}}, bound).StatusCode)
	noSession(w.callback(url.Values{"code": {code}, "state": {state}}, bound), http.StatusBadRequest, used)

	authorize, bound = w.begin()
	_, state = w.discord.approve(authorize, ana)
	w.s.authMu.Lock()
	w.s.attempts[state] = attempt{verifier: w.s.attempts[state].verifier, expires: time.Now().Add(-time.Second)}
	w.s.authMu.Unlock()
	noSession(w.callback(url.Values{"code": {"x"}, "state": {state}}, bound), http.StatusBadRequest, used)

	authorize, bound = w.begin()
	_, state = w.discord.approve(authorize, ana)
	noSession(w.callback(url.Values{"error": {"access_denied"}, "state": {state}}, bound), http.StatusUnauthorized, "You cancelled signing in")

	authorize, bound = w.begin()
	code, state = w.discord.approve(authorize, ana)
	w.discord.mu.Lock()
	w.discord.failing = true
	w.discord.mu.Unlock()
	noSession(w.callback(url.Values{"code": {code}, "state": {state}}, bound), http.StatusBadGateway, "Try again with Discord")
	w.discord.mu.Lock()
	w.discord.failing = false
	w.discord.mu.Unlock()

	// A code issued to another sign-in attempt fails PKCE verification.
	first, _ := w.begin()
	stolen, _ := w.discord.approve(first, ana)
	second, bound := w.begin()
	_, state = w.discord.approve(second, ana)
	noSession(w.callback(url.Values{"code": {stolen}, "state": {state}}, bound), http.StatusBadGateway, "confirm your Discord account")
}

func TestSignInIsRateLimited(t *testing.T) {
	w := newWorld(t)
	w.s.authRate = rate.Every(time.Hour)
	limited := 0
	for range 12 {
		if w.do(http.MethodGet, "/auth/discord/login").StatusCode == http.StatusTooManyRequests {
			limited++
		}
	}
	assert.Equal(t, 2, limited)
}

func TestParseTrustedProxies(t *testing.T) {
	trusted, err := ParseTrustedProxies(" 127.0.0.1, ::1 10.88.0.0/16,::ffff:192.0.2.9\t2001:db8::/32 ")
	require.NoError(t, err)
	assert.Equal(t, []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("::1/128"),
		netip.MustParsePrefix("10.88.0.0/16"), netip.MustParsePrefix("192.0.2.9/32"), netip.MustParsePrefix("2001:db8::/32")}, trusted)
	for _, bad := range []string{"localhost", "127.0.0.1:8080", "10.0.0.0/33", "fe80::1%eth0", "127.0.0.1;::1"} {
		_, err := ParseTrustedProxies(bad)
		assert.Error(t, err, bad)
	}
	env := map[string]string{"PUBLIC_URL": "https://game.example.org", "DISCORD_CLIENT_ID": testClientID, "DISCORD_CLIENT_SECRET": testSecret,
		"TRUSTED_PROXY": "127.0.0.1,::1"}
	c, err := ConfigFromEnv(func(k string) string { return env[k] })
	require.NoError(t, err)
	assert.Len(t, c.TrustedProxies, 2)
	env["TRUSTED_PROXY"] = "nginx"
	_, err = ConfigFromEnv(func(k string) string { return env[k] })
	assert.ErrorContains(t, err, "TRUSTED_PROXY")
}

func TestClientIPTrustsOnlyConfiguredProxies(t *testing.T) {
	req := func(remote string, forwarded ...string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/auth/discord/login", nil)
		r.RemoteAddr = remote
		for _, f := range forwarded {
			r.Header.Add("X-Forwarded-For", f)
		}
		return r
	}
	direct := New(nil, nil, Config{})
	assert.Equal(t, "203.0.113.9", direct.resolveClientIP(req("203.0.113.9:5000", "198.51.100.1")), "without a proxy the header is ignored")
	assert.Equal(t, "127.0.0.1", direct.resolveClientIP(req("127.0.0.1:5000", "198.51.100.1")), "loopback isn't trusted unless configured")
	trusted, err := ParseTrustedProxies("127.0.0.1, ::1, 10.88.0.0/16")
	require.NoError(t, err)
	proxied := New(nil, nil, Config{TrustedProxies: trusted})
	for _, c := range []struct {
		name, remote string
		forwarded    []string
		want         string
	}{
		{"single client", "127.0.0.1:5000", []string{"198.51.100.1"}, "198.51.100.1"},
		{"the proxy's own hop wins over forged ones", "127.0.0.1:5000", []string{"6.6.6.6, 198.51.100.2"}, "198.51.100.2"},
		{"repeated headers form one list", "127.0.0.1:5000", []string{"6.6.6.6", "198.51.100.3"}, "198.51.100.3"},
		{"nginx appending the client Cloudflare already listed", "127.0.0.1:5000", []string{"198.51.100.4, 198.51.100.4"}, "198.51.100.4"},
		{"trusted hops are skipped", "127.0.0.1:5000", []string{"6.6.6.6, 198.51.100.5, 10.88.0.7, 127.0.0.1"}, "198.51.100.5"},
		{"IPv6 loopback proxy", "[::1]:5000", []string{"2001:db8::7"}, "2001:db8::7"},
		{"IPv4-mapped proxy", "[::ffff:127.0.0.1]:5000", []string{"198.51.100.6"}, "198.51.100.6"},
		{"IPv4-mapped client", "127.0.0.1:5000", []string{"::ffff:198.51.100.7"}, "198.51.100.7"},
		{"client with a port", "127.0.0.1:5000", []string{"198.51.100.8:4321"}, "198.51.100.8"},
		{"proxy inside a CIDR range", "10.88.0.1:5000", []string{"198.51.100.9"}, "198.51.100.9"},
		{"untrusted peers can't forward", "203.0.113.9:5000", []string{"198.51.100.1"}, "203.0.113.9"},
		{"just outside the CIDR range", "10.89.0.1:5000", []string{"198.51.100.1"}, "10.89.0.1"},
		{"no header", "127.0.0.1:5000", nil, "127.0.0.1"},
		{"empty header", "127.0.0.1:5000", []string{""}, "127.0.0.1"},
		{"malformed nearest hop", "127.0.0.1:5000", []string{"198.51.100.1, garbage"}, "127.0.0.1"},
		{"malformed hop behind a trusted one", "127.0.0.1:5000", []string{"garbage, 10.88.0.2"}, "10.88.0.2"},
		{"malformed entries beyond the client are ignored", "127.0.0.1:5000", []string{"garbage, 198.51.100.2"}, "198.51.100.2"},
		{"only trusted hops", "127.0.0.1:5000", []string{"10.88.0.3, ::1"}, "10.88.0.3"},
	} {
		assert.Equal(t, c.want, proxied.resolveClientIP(req(c.remote, c.forwarded...)), c.name)
	}
}

// TestProxiedClientIPReachesLogs mirrors Cloudflare → nginx → Lowtide: every request
// comes from the loopback proxy with the client last in X-Forwarded-For.
func TestProxiedClientIPReachesLogs(t *testing.T) {
	w := newWorld(t)
	var err error
	w.s.trustedProxies, err = ParseTrustedProxies("127.0.0.1,::1")
	require.NoError(t, err)
	w.forwardedFor = "6.6.6.6, 198.51.100.7"
	session := w.login(ana)
	first := w.dial(session)
	defer first.CloseNow()
	next(t, first, protocol.State)
	assert.Equal(t, http.StatusUnauthorized, w.dialStatus(nil))

	// The rider moves to another network: the newer connection's address is logged, and
	// kept for the disconnect even after other requests arrive from elsewhere.
	w.forwardedFor = "198.51.100.8"
	second := w.dial(session)
	defer second.CloseNow()
	next(t, first, protocol.Replaced)
	next(t, second, protocol.State)
	w.forwardedFor = "198.51.100.9"
	assert.Equal(t, http.StatusUnauthorized, w.dialStatus(nil))
	second.Close(websocket.StatusNormalClosure, "")
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		assert.NotEmpty(c, w.logs.logged(t, "player disconnected"))
	}, 3*time.Second, 10*time.Millisecond)

	assert.Equal(t, []map[string]any{event(t, "player signed in", "player_id", 1, "ip", "198.51.100.7", "account", "discord")}, w.logs.logged(t, "player signed in"))
	assert.Equal(t, []map[string]any{event(t, "player connected", "player_id", 1, "nickname", "Ana Lopez", "ip", "198.51.100.7", "account", "discord")}, w.logs.logged(t, "player connected"))
	assert.Equal(t, []map[string]any{event(t, "player connection replaced", "player_id", 1, "ip", "198.51.100.8")}, w.logs.logged(t, "player connection replaced"))
	assert.Equal(t, []map[string]any{event(t, "player disconnected", "player_id", 1, "nickname", "Ana Lopez", "ip", "198.51.100.8", "account", "discord")}, w.logs.logged(t, "player disconnected"))
	assert.Equal(t, []map[string]any{
		event(t, "rejected game connection", "ip", "198.51.100.7", "reason", "not signed in"),
		event(t, "rejected game connection", "ip", "198.51.100.9", "reason", "not signed in"),
	}, w.logs.logged(t, "rejected game connection"))
	logs := w.logs.String()
	assert.NotContains(t, logs, "127.0.0.1")
	assert.NotContains(t, logs, "6.6.6.6", "forged entries are never used")
	assert.NotContains(t, logs, session.Value, "session tokens are never logged")
}

// TestClientIPOnDualStackListener listens like the container (-addr :8080) and checks
// each loopback form a proxy on the same host can connect from.
func TestClientIPOnDualStackListener(t *testing.T) {
	logs := &logBuffer{}
	trusted, err := ParseTrustedProxies("127.0.0.1, ::1")
	require.NoError(t, err)
	s := New(nil, nil, Config{PublicURL: "https://game.example.org", TrustedProxies: trusted, Logger: slog.New(slog.NewJSONHandler(logs, nil))})
	listener, err := net.Listen("tcp", ":0")
	require.NoError(t, err)
	ts := &httptest.Server{Listener: listener, Config: &http.Server{Handler: s.Handler()}}
	ts.Start()
	defer ts.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	for i, host := range []string{"127.0.0.1", "[::1]", "[::ffff:127.0.0.1]"} {
		req, err := http.NewRequest(http.MethodGet, fmt.Sprintf("http://%s:%d/play", host, port), nil)
		require.NoError(t, err)
		client := fmt.Sprintf("198.51.100.%d", 10+i)
		req.Header.Set("X-Forwarded-For", client)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err, host)
		resp.Body.Close()
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		assert.Contains(t, logs.logged(t, "rejected game connection"), event(t, "rejected game connection", "ip", client, "reason", "not signed in"), host)
	}
}

func TestExpiredAndRevokedSessionsCannotPlay(t *testing.T) {
	w := newWorld(t)
	raw := make([]byte, 32)
	rand.Read(raw)
	sum := sha256.Sum256(raw)
	_, err := w.db.Login(storage.Identity{ID: ana.ID, Name: "ana", DisplayName: "Ana Lopez"}, sum[:], time.Now().Add(-time.Minute))
	require.NoError(t, err)
	expired := &http.Cookie{Name: cookieName, Value: hex.EncodeToString(raw)}
	assert.Equal(t, http.StatusUnauthorized, w.dialStatus(expired))
	assert.Equal(t, http.StatusUnauthorized, w.do(http.MethodGet, "/auth/session", expired).StatusCode)
	assert.Contains(t, body(t, w.do(http.MethodGet, "/", expired)), "Sign in with Discord")

	session := w.login(ana)
	other := w.login(ana)
	conn := w.dial(session)
	defer conn.CloseNow()
	p := next(t, conn, protocol.State).Player
	require.NotNil(t, p)
	assert.Equal(t, "Ana Lopez", p.Name)
	send(t, conn, game.ActStarter, 1, 0)
	next(t, conn, protocol.State)
	send(t, conn, game.ActMove, 2, 0)
	for m := next(t, conn, protocol.World); m.Pos.X != game.Start.X+1; m = next(t, conn, protocol.World) {
	}

	crossSite, err := http.NewRequest(http.MethodPost, w.url+"/auth/logout", nil)
	require.NoError(t, err)
	crossSite.Header.Set("Origin", "https://evil.example")
	crossSite.AddCookie(session)
	resp, err := http.DefaultClient.Do(crossSite)
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusForbidden, resp.StatusCode, "cross-site logout")

	out := w.do(http.MethodPost, "/auth/logout", session)
	require.Equal(t, http.StatusNoContent, out.StatusCode)
	cleared := cookie(out, cookieName)
	require.NotNil(t, cleared)
	assert.Negative(t, cleared.MaxAge)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for {
		if _, _, err := conn.Read(ctx); err != nil {
			require.NotErrorIs(t, err, context.DeadlineExceeded, "logout must close the game connection")
			break
		}
	}
	assert.Equal(t, http.StatusUnauthorized, w.dialStatus(session), "revoked session")
	assert.Equal(t, http.StatusUnauthorized, w.do(http.MethodGet, "/auth/session", session).StatusCode)

	// Logging out one browser keeps the player, its unsaved movement, and other sessions.
	again := w.dial(other)
	defer again.CloseNow()
	resumed := next(t, again, protocol.State).Player
	assert.Equal(t, p.ID, resumed.ID)
	assert.Len(t, resumed.Party, 1)
	assert.Equal(t, game.Start.X+1, resumed.Pos.X)
}

func TestConfigFromEnv(t *testing.T) {
	env := func(values map[string]string) func(string) string { return func(k string) string { return values[k] } }
	_, err := ConfigFromEnv(env(nil))
	require.Error(t, err)
	for _, name := range []string{"PUBLIC_URL", "DISCORD_CLIENT_ID", "DISCORD_CLIENT_SECRET"} {
		assert.ErrorContains(t, err, name)
	}
	_, err = ConfigFromEnv(env(map[string]string{"PUBLIC_URL": "10.0.0.176/game", "DISCORD_CLIENT_ID": "abc", "DISCORD_CLIENT_SECRET": "s"}))
	assert.ErrorContains(t, err, "PUBLIC_URL")
	assert.ErrorContains(t, err, "numeric application ID")
	_, err = ConfigFromEnv(env(map[string]string{"PUBLIC_URL": "https://a.example", "DISCORD_CLIENT_ID": "1", "DISCORD_CLIENT_SECRET": "s", "TRUSTED_PROXY": "proxy"}))
	assert.ErrorContains(t, err, "TRUSTED_PROXY")
	c, err := ConfigFromEnv(env(map[string]string{"PUBLIC_URL": "http://10.0.0.176/", "DISCORD_CLIENT_ID": " 1234567890 ", "DISCORD_CLIENT_SECRET": "s"}))
	require.NoError(t, err)
	assert.Equal(t, "http://10.0.0.176/auth/discord/callback", c.RedirectURL())
	assert.Equal(t, "1234567890", c.ClientID)
	assert.Equal(t, c.RedirectURL(), newOAuth(c).RedirectURL)
	assert.Equal(t, "https://discord.com/oauth2/authorize", newOAuth(c).Endpoint.AuthURL)
	assert.Equal(t, DefaultPvPXPMultiplier, c.PvPXPMultiplier)

	valid := map[string]string{"PUBLIC_URL": "https://a.example", "DISCORD_CLIENT_ID": "1", "DISCORD_CLIENT_SECRET": "s"}
	for raw, want := range map[string]float64{"0": 0, " 0.25 ": .25, "1": 1} {
		valid["PVP_XP_MULTIPLIER"] = raw
		c, err := ConfigFromEnv(env(valid))
		require.NoError(t, err)
		assert.Equal(t, want, c.PvPXPMultiplier)
	}
	for _, raw := range []string{"-0.1", "1.5", "half", "NaN", "Inf"} {
		valid["PVP_XP_MULTIPLIER"] = raw
		_, err := ConfigFromEnv(env(valid))
		assert.ErrorContains(t, err, "PVP_XP_MULTIPLIER", raw)
	}
}

func TestDisplayName(t *testing.T) {
	for in, want := range map[string]string{
		"  Ana   Lopez ":               "Ana Lopez",
		"\u202eevil\u0000name":         "evilname",
		"Zoë 🌊 Tide":                   "Zoë Tide",
		"averyveryverylongdisplayname": "averyveryverylon",
		"🌊🌊":                           "",
	} {
		assert.Equal(t, want, displayName(in, game.MaxNicknameRunes), "%q", in)
	}
}
