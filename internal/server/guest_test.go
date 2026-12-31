package server

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
	"lowtide/internal/storage"
)

// guest presses Play Now in a browser without a session and returns the new session cookie.
func (w *world) guest() *http.Cookie {
	w.t.Helper()
	resp := w.do(http.MethodPost, "/auth/guest")
	require.Equal(w.t, http.StatusSeeOther, resp.StatusCode, body(w.t, resp))
	assert.Equal(w.t, w.url+"/", resp.Header.Get("Location"))
	session := cookie(resp, cookieName)
	require.NotNil(w.t, session)
	return session
}

// post submits a same-origin form.
func (w *world) post(path string, form url.Values, cookies ...*http.Cookie) *http.Response {
	w.t.Helper()
	req, err := http.NewRequest(http.MethodPost, w.url+path, strings.NewReader(form.Encode()))
	require.NoError(w.t, err)
	req.Header.Set("Origin", w.url)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	require.NoError(w.t, err)
	w.t.Cleanup(func() { resp.Body.Close() })
	return resp
}

// link signs in with Discord as u from the browser with session, as Link Discord does,
// and returns the callback's response.
func (w *world) link(session *http.Cookie, u discordUser) *http.Response {
	w.t.Helper()
	resp := w.do(http.MethodGet, "/auth/discord/login", session)
	require.Equal(w.t, http.StatusFound, resp.StatusCode)
	attempt := cookie(resp, attemptCookie)
	require.NotNil(w.t, attempt)
	code, state := w.discord.approve(resp.Header.Get("Location"), u)
	return w.callback(url.Values{"code": {code}, "state": {state}}, attempt, session)
}

// account is what /auth/session says about the browser's session, or nil when signed out.
func (w *world) account(session *http.Cookie) map[string]any {
	w.t.Helper()
	resp := w.do(http.MethodGet, "/auth/session", session)
	if resp.StatusCode == http.StatusUnauthorized {
		return nil
	}
	require.Equal(w.t, http.StatusOK, resp.StatusCode)
	var out map[string]any
	require.NoError(w.t, json.NewDecoder(resp.Body).Decode(&out))
	return out
}

func (w *world) session(c *http.Cookie) storage.Session {
	w.t.Helper()
	raw, err := hex.DecodeString(c.Value)
	require.NoError(w.t, err)
	sum := sha256.Sum256(raw)
	s, err := w.db.Session(sum[:], time.Now())
	require.NoError(w.t, err)
	return s
}

// rider connects the browser with session and chooses a starter.
func rider(t *testing.T, w *world, session *http.Cookie) *challenger {
	c := w.dial(session)
	t.Cleanup(func() { c.CloseNow() })
	next(t, c, protocol.State)
	send(t, c, game.ActStarter, 0, 0)
	return &challenger{t, w, c, next(t, c, protocol.State).Player.ID}
}

// closes waits for the server to close c.
func closes(t *testing.T, c *websocket.Conn) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for {
		if _, _, err := c.Read(ctx); err != nil {
			require.NotErrorIs(t, err, context.DeadlineExceeded, "the connection stays open")
			return
		}
	}
}

func TestPlayNowCreatesAndResumesAGuest(t *testing.T) {
	path := t.TempDir() + "/world.db"
	discord := newFakeDiscord(t)
	w := startWorld(t, path, discord)
	page := body(t, w.do(http.MethodGet, "/"))
	assert.Contains(t, page, `<form method="post" action="`+w.url+`/auth/guest"><button class="button" type="submit">Play Now</button></form>`)
	assert.Contains(t, page, "Sign in with Discord")
	assert.Contains(t, page, "No account needed: your progress saves automatically.")
	assert.NotContains(t, page, "deleted")
	assert.NotContains(t, page, "<script", "the landing page has no JavaScript")

	crossSite, err := http.NewRequest(http.MethodPost, w.url+"/auth/guest", nil)
	require.NoError(t, err)
	crossSite.Header.Set("Origin", "https://evil.example")
	resp, err := http.DefaultClient.Do(crossSite)
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusForbidden, resp.StatusCode, "another site can't start a guest")
	assert.Zero(t, w.db.Guests())

	session := w.guest()
	assert.True(t, session.HttpOnly)
	assert.Equal(t, http.SameSiteLaxMode, session.SameSite)
	assert.Equal(t, "/", session.Path)
	assert.Equal(t, int(guestSessionLifetime/time.Second), session.MaxAge)
	assert.Len(t, session.Value, 64)
	again := w.do(http.MethodPost, "/auth/guest", session)
	require.Equal(t, http.StatusSeeOther, again.StatusCode)
	assert.Nil(t, cookie(again, cookieName), "Play Now resumes the browser's guest")
	assert.Equal(t, int64(1), w.db.Guests())
	assert.Equal(t, "game file /", body(t, w.do(http.MethodGet, "/", session)))
	assert.Equal(t, map[string]any{"discord": "", "guest": true}, w.account(session))

	r := rider(t, w, session)
	assert.Equal(t, w.session(session).PlayerID, r.id, "the server, not the client, names the player")
	send(t, r.c, game.ActMove, 2, 0)
	for m := next(t, r.c, protocol.World); m.Pos.X != game.Start.X+1; m = next(t, r.c, protocol.World) {
	}
	assert.Contains(t, w.logs.logged(t, "guest created"), event(t, "guest created", "player_id", r.id, "account", "guest", "ip", "127.0.0.1"))
	assert.Contains(t, w.logs.logged(t, "player connected"), event(t, "player connected", "player_id", r.id, "nickname", game.GuestName(r.id), "account", "guest", "ip", "127.0.0.1"))
	w.waitGauges(1, 0)
	assert.Equal(t, 1.0, gauge(t, w.scrape(), "lowtide_guest_accounts"))
	assert.Equal(t, 1.0, gauge(t, w.scrape(), "lowtide_connected_guests"))
	assert.Equal(t, 0.0, gauge(t, w.scrape(), "lowtide_player_accounts"))
	r.c.CloseNow()
	w.waitGauges(0, 0)
	assert.Equal(t, 0.0, gauge(t, w.scrape(), "lowtide_connected_guests"))

	resumed := w.dial(session)
	p := next(t, resumed, protocol.State).Player
	assert.Equal(t, [2]int{game.Start.X + 1, 1}, [2]int{p.Pos.X, len(p.Party)}, "a reload resumes the guest")
	assert.Equal(t, game.GuestName(r.id), p.Name, "the welcome state carries the generated name")
	resumed.CloseNow()
	w.stop()

	w = startWorld(t, path, discord)
	restarted := w.dial(session)
	defer restarted.CloseNow()
	p = next(t, restarted, protocol.State).Player
	assert.Equal(t, r.id, p.ID)
	assert.Equal(t, [2]int{game.Start.X + 1, 1}, [2]int{p.Pos.X, len(p.Party)}, "guests survive a restart")
	assert.Equal(t, int64(1), w.db.Guests())
}

func TestGuestCreationIsRateLimited(t *testing.T) {
	w := newWorld(t)
	w.s.guestRate = rate.Every(time.Hour)
	var first *http.Cookie
	for range guestBurst {
		first = w.guest()
	}
	limited := w.do(http.MethodPost, "/auth/guest")
	assert.Equal(t, http.StatusTooManyRequests, limited.StatusCode)
	assert.NotEmpty(t, limited.Header.Get("Retry-After"))
	page := body(t, limited)
	assert.Contains(t, page, "Too many new games")
	assert.Contains(t, page, "Play Now", "the page still offers both ways in")
	assert.Equal(t, http.StatusSeeOther, w.do(http.MethodPost, "/auth/guest", first).StatusCode, "resuming costs nothing")
	assert.Equal(t, int64(guestBurst), w.db.Guests())

	// Every address shares an overall limit too.
	w.s.authMu.Lock()
	clear(w.s.guestLimits)
	w.s.guestRate, w.s.guestLimit = rate.Inf, rate.NewLimiter(rate.Every(time.Hour), 2)
	w.s.authMu.Unlock()
	w.guest()
	w.guest()
	assert.Equal(t, http.StatusTooManyRequests, w.do(http.MethodPost, "/auth/guest").StatusCode)
	assert.Equal(t, int64(guestBurst+2), w.db.Guests())
}

func TestGuestsPlayTogether(t *testing.T) {
	w := newWorld(t)
	a, b := rider(t, w, w.guest()), rider(t, w, w.guest())
	send(t, a.c, game.ActMove, 2, 0)
	for seen := false; !seen; {
		for _, avatar := range next(t, b.c, protocol.World).Nearby {
			seen = seen || avatar.ID == a.id && avatar.Name == game.GuestName(a.id)
		}
	}

	id, turn := startDuel(t, a, b)
	sendDuel(t, a.c, game.ActFlee, 0, turn, id)
	next(t, a.c, protocol.State)
	next(t, b.c, protocol.State)
	history, _, err := w.db.History(b.id, a.id, nil, 0, 10)
	require.NoError(t, err)
	assert.Len(t, history, 1, "guests' duels are recorded")

	a.team([]game.Monster{traded(1, 0, 5), traded(2, 12, 9)}, nil)
	b.team([]game.Monster{traded(4, 30, 11)}, nil)
	trade := open(t, a, b)
	rev := offerBoth(t, a, b, trade, 2, 4)
	send(t, a.c, game.ActTradeConfirm, rev, trade)
	a.view()
	b.view()
	send(t, b.c, game.ActTradeConfirm, rev, trade)
	a.closed()
	b.closed()
	next(t, a.c, protocol.State)
	next(t, b.c, protocol.State)
	assert.Equal(t, 30, a.saved().Party[1].Species, "guests trade")
	assert.Equal(t, 12, b.saved().Party[0].Species)
}

func TestLinkingDiscordKeepsTheGuestsRider(t *testing.T) {
	w := newWorld(t)
	guest := w.guest()
	r := rider(t, w, guest)
	send(t, r.c, game.ActMove, 2, 0)
	for m := next(t, r.c, protocol.World); m.Pos.X != game.Start.X+1; m = next(t, r.c, protocol.World) {
	}
	before := r.live()

	resp := w.link(guest, ana)
	require.Equal(t, http.StatusSeeOther, resp.StatusCode, body(t, resp))
	assert.Equal(t, w.url+"/", resp.Header.Get("Location"))
	linked := cookie(resp, cookieName)
	require.NotNil(t, linked)
	assert.NotEqual(t, guest.Value, linked.Value, "linking rotates the session")
	assert.Equal(t, int(sessionLifetime/time.Second), linked.MaxAge)
	closes(t, r.c)
	assert.Nil(t, w.account(guest), "the guest session ends")
	assert.Equal(t, map[string]any{"discord": "Ana Lopez (@ana)", "guest": false}, w.account(linked))
	assert.Equal(t, game.GuestName(r.id), before.Name)
	before.Name = "Ana Lopez"
	assert.Equal(t, before, r.saved(), "the rider keeps its progress and, never having chosen a name, takes its Discord name")
	assert.Contains(t, w.logs.logged(t, "guest linked Discord"), event(t, "guest linked Discord", "player_id", r.id, "account", "discord", "ip", "127.0.0.1"))

	c := w.dial(linked)
	p := next(t, c, protocol.State).Player
	assert.Equal(t, [2]int64{r.id, int64(game.Start.X + 1)}, [2]int64{p.ID, int64(p.Pos.X)})
	assert.Equal(t, before.Party, p.Party)
	c.CloseNow()
	elsewhere := w.dial(w.login(ana))
	defer elsewhere.CloseNow()
	assert.Equal(t, r.id, next(t, elsewhere, protocol.State).Player.ID, "another device signs in to the same rider")
	assert.Equal(t, 0.0, gauge(t, w.scrape(), "lowtide_guest_accounts"))
	assert.Equal(t, 1.0, gauge(t, w.scrape(), "lowtide_player_accounts"))

	// Signing in again while signed in with Discord is an ordinary sign-in.
	ben1 := w.login(ben)
	benID := w.session(ben1).PlayerID
	again := w.link(ben1, ben)
	require.Equal(t, http.StatusSeeOther, again.StatusCode)
	assert.Equal(t, benID, w.session(cookie(again, cookieName)).PlayerID)
	assert.Nil(t, w.account(ben1), "the replaced session is revoked")
}

func TestLinkingAnotherPlayersAccountAsksFirst(t *testing.T) {
	w := newWorld(t)
	owner := newChallenger(t, w, ana)
	ownerBefore := owner.saved()
	guest := w.guest()
	r := rider(t, w, guest)
	guestBefore := r.saved()

	conflict := func() *http.Cookie {
		t.Helper()
		resp := w.link(guest, ana)
		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Nil(t, cookie(resp, cookieName), "nothing changes yet")
		page := body(t, resp)
		for _, s := range []string{game.GuestName(r.id), "Ana Lopez", "Keep playing as guest", "Continue with my Discord rider", "never merges", "deleted after 30 days"} {
			assert.Contains(t, page, s)
		}
		assert.Contains(t, resp.Header.Get("Content-Security-Policy"), "form-action 'self'")
		choice := cookie(resp, choiceCookie)
		require.NotNil(t, choice)
		assert.True(t, choice.HttpOnly)
		assert.Equal(t, "/auth/discord/", choice.Path)
		return choice
	}
	unchanged := func() {
		t.Helper()
		assert.Equal(t, guestBefore, r.saved())
		assert.Equal(t, ownerBefore, owner.saved())
		assert.Equal(t, map[string]any{"discord": "", "guest": true}, w.account(guest))
	}
	choose := func(pick string, cookies ...*http.Cookie) *http.Response {
		return w.post("/auth/discord/choose", url.Values{"account": {pick}}, cookies...)
	}

	choice := conflict()
	unchanged()
	assert.Equal(t, http.StatusBadRequest, choose("discord", guest).StatusCode, "no pending choice")
	crossSite, err := http.NewRequest(http.MethodPost, w.url+"/auth/discord/choose", strings.NewReader("account=discord"))
	require.NoError(t, err)
	crossSite.Header.Set("Origin", "https://evil.example")
	crossSite.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	crossSite.AddCookie(choice)
	crossSite.AddCookie(guest)
	resp, err := http.DefaultClient.Do(crossSite)
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
	other := w.guest()
	assert.Equal(t, http.StatusBadRequest, choose("discord", choice, other).StatusCode, "another session can't use the choice")
	assert.Equal(t, http.StatusBadRequest, choose("discord", choice, guest).StatusCode, "the choice is single-use")
	assert.Equal(t, map[string]any{"discord": "", "guest": true}, w.account(other))
	unchanged()

	assert.Equal(t, http.StatusBadRequest, choose("merge", conflict(), guest).StatusCode)
	unchanged()

	keep := choose("guest", conflict(), guest)
	require.Equal(t, http.StatusSeeOther, keep.StatusCode)
	assert.Nil(t, cookie(keep, cookieName))
	unchanged()

	signedIn := choose("discord", conflict(), guest)
	require.Equal(t, http.StatusSeeOther, signedIn.StatusCode)
	session := cookie(signedIn, cookieName)
	require.NotNil(t, session)
	assert.Equal(t, owner.id, w.session(session).PlayerID, "the browser continues as the Discord account's rider")
	assert.Nil(t, w.account(guest), "and leaves the guest")
	closes(t, r.c)
	assert.Equal(t, guestBefore, r.saved(), "the guest rider is kept until it expires")
	assert.Equal(t, ownerBefore, owner.saved())
	assert.Equal(t, 2.0, gauge(t, w.scrape(), "lowtide_guest_accounts"))
	assert.Equal(t, 1.0, gauge(t, w.scrape(), "lowtide_player_accounts"))
}

// A link finishes only in the browser, and with the session, that started it, so nobody
// can attach their Discord account to someone else's guest or the reverse.
func TestLinkMustFinishWhereItStarted(t *testing.T) {
	w := newWorld(t)
	attacker, victim := w.guest(), w.guest()
	resp := w.do(http.MethodGet, "/auth/discord/login", attacker)
	require.Equal(t, http.StatusFound, resp.StatusCode)
	attempt := cookie(resp, attemptCookie)
	code, state := w.discord.approve(resp.Header.Get("Location"), ana)
	query := url.Values{"code": {code}, "state": {state}}

	assert.Equal(t, http.StatusBadRequest, w.callback(query, victim).StatusCode, "the victim's browser lacks the attempt")
	resp = w.do(http.MethodGet, "/auth/discord/login", attacker)
	attempt = cookie(resp, attemptCookie)
	code, state = w.discord.approve(resp.Header.Get("Location"), ana)
	changed := w.callback(url.Values{"code": {code}, "state": {state}}, attempt, victim)
	assert.Equal(t, http.StatusBadRequest, changed.StatusCode, "the session changed since the link started")
	assert.Contains(t, body(t, changed), "session changed")
	assert.Equal(t, http.StatusBadRequest, w.callback(url.Values{"code": {code}, "state": {state}}, attempt, attacker).StatusCode, "attempts are single-use")
	for _, s := range []*http.Cookie{attacker, victim} {
		assert.Equal(t, map[string]any{"discord": "", "guest": true}, w.account(s))
	}
	assert.NotContains(t, []int64{w.session(attacker).PlayerID, w.session(victim).PlayerID}, w.session(w.login(ana)).PlayerID,
		"Ana's account was never linked to either guest")
}

func TestInactiveGuestsExpire(t *testing.T) {
	w := newWorld(t)
	later := time.Now().Add(guestLifetime + 24*time.Hour)
	dee := newChallenger(t, w, ana)
	stale := w.guest()
	gone := rider(t, w, stale)
	id, turn := startDuel(t, dee, gone)
	sendDuel(t, gone.c, game.ActFlee, 0, turn, id)
	next(t, gone.c, protocol.State)
	next(t, dee.c, protocol.State)
	deeBefore := dee.saved()

	playing := rider(t, w, w.guest())
	fresh := rider(t, w, w.guest())
	ben := newChallenger(t, w, ben)
	dueling := rider(t, w, w.guest())
	startDuel(t, ben, dueling)
	gone.c.CloseNow()
	fresh.c.CloseNow()
	dueling.c.CloseNow()
	w.waitGauges(3, 1)
	require.NoError(t, w.db.MarkSeen(fresh.id, later))
	w.s.mu.Lock()
	require.NotNil(t, w.s.duels[dueling.id], "a duel outlasts a dropped connection")
	w.s.mu.Unlock()

	w.s.expireGuests(later)
	assert.Contains(t, w.logs.logged(t, "expired guest accounts removed"), event(t, "expired guest accounts removed", "count", 1))
	assert.Nil(t, w.account(stale), "the expired guest's session ends")
	assert.Equal(t, http.StatusUnauthorized, w.dialStatus(stale))
	assert.Equal(t, deeBefore, dee.saved(), "other players keep everything")
	history, _, err := w.db.History(dee.id, 0, nil, 0, 10)
	require.NoError(t, err)
	require.Len(t, history, 1)
	assert.Equal(t, game.GuestName(gone.id), history[0].OpponentName, "duel history keeps the expired guest's name")
	_, err = w.db.DuelDetail(dee.id, history[0].ID)
	require.NoError(t, err)
	for _, kept := range []*challenger{playing, fresh, dueling, ben, dee} {
		_, err := w.db.Summary(kept.id)
		assert.NoError(t, err, "player %d", kept.id)
	}
	send(t, playing.c, game.ActMove, 2, 0)
	next(t, playing.c, protocol.World)
	assert.Equal(t, 3.0, gauge(t, w.scrape(), "lowtide_guest_accounts"))

	// A new Play Now in the expired guest's browser starts over.
	resp := w.do(http.MethodPost, "/auth/guest", stale)
	require.Equal(t, http.StatusSeeOther, resp.StatusCode)
	assert.NotEqual(t, gone.id, w.session(cookie(resp, cookieName)).PlayerID)
}

// Expiry checks and deletes a guest under the simulation lock, and connecting rechecks the
// session under it, so a guest connecting as it expires either plays on or finds its
// session ended, never playing a deleted rider.
func TestConnectingGuestsAreNeverExpired(t *testing.T) {
	w := newWorld(t)
	later := time.Now().Add(guestLifetime + 24*time.Hour)
	outcomes := map[int]int{}
	defer func() { t.Logf("connection outcomes by status: %v", outcomes) }()
	for i := range 30 {
		session := w.guest()
		id := w.session(session).PlayerID
		var conn *websocket.Conn
		var status int
		var wg sync.WaitGroup
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			h := http.Header{"Origin": {w.url}, "Cookie": {session.Name + "=" + session.Value}}
			c, resp, err := websocket.Dial(ctx, "ws"+w.url[4:]+"/play", &websocket.DialOptions{HTTPHeader: h})
			if err == nil {
				conn, status = c, http.StatusSwitchingProtocols
			} else if resp != nil {
				status = resp.StatusCode
			}
		})
		// Staggering expiry lands it before, during and after connecting.
		wg.Go(func() { time.Sleep(time.Duration(i) * 100 * time.Microsecond); w.s.expireGuests(later) })
		wg.Wait()
		outcomes[status]++
		if status == http.StatusSwitchingProtocols {
			p := next(t, conn, protocol.State).Player
			assert.Equal(t, id, p.ID)
			summary, err := w.db.Summary(id)
			require.NoError(t, err)
			assert.NotZero(t, summary.LastSeen, "a connected guest is never expired")
			assert.NotNil(t, w.account(session))
			conn.CloseNow()
			continue
		}
		require.Equal(t, http.StatusUnauthorized, status)
		assert.Nil(t, w.account(session))
	}
}

// Generated names repeat, so everything that targets a rider uses its ID.
func TestGuestsSharingAGeneratedNameStayDistinct(t *testing.T) {
	path := filepath.Join(t.TempDir(), "world.db")
	w := startWorld(t, path, newFakeDiscord(t))
	w.s.guestRate, w.s.guestLimit = rate.Inf, rate.NewLimiter(rate.Inf, 0)
	filler := func(until int64) {
		for {
			id, err := w.db.CreateGuest([]byte(fmt.Sprint("filler", until, time.Now().UnixNano())), time.Now().Add(time.Hour))
			require.NoError(t, err)
			if id == until {
				return
			}
		}
	}
	filler(72)
	a := rider(t, w, w.guest())
	filler(81)
	b := rider(t, w, w.guest())
	require.Equal(t, [2]int64{73, 82}, [2]int64{a.id, b.id})
	name := game.GuestName(a.id)
	require.Equal(t, name, game.GuestName(b.id), "guests 73 and 82 share a generated name")
	assert.Equal(t, name, a.live().Name)

	send(t, a.c, game.ActMove, 2, 0)
	for seen := false; !seen; {
		for _, avatar := range next(t, b.c, protocol.World).Nearby {
			seen = seen || avatar.ID == a.id && avatar.Name == name
		}
	}

	a.ready()
	b.ready()
	send(t, a.c, game.ActChallenge, int(b.id), 0)
	invite := next(t, b.c, protocol.Invite).Challenge
	require.NotNil(t, invite)
	assert.Equal(t, [2]any{a.id, name}, [2]any{invite.Rider.ID, invite.Rider.Name})
	send(t, b.c, game.ActAccept, int(a.id), invite.ID)
	p := next(t, a.c, protocol.State).Player
	next(t, b.c, protocol.State)
	require.NotNil(t, p.Battle)
	sendDuel(t, a.c, game.ActFlee, 0, p.Turn, p.Battle.MatchID)
	next(t, a.c, protocol.State)
	next(t, b.c, protocol.State)

	records := ask(t, w, b.c, b.id, game.ActRecords, 0, page(0, 6, 0), protocol.BattleRecord).Records
	require.NotNil(t, records)
	require.Len(t, records.Rivals, 1)
	assert.Equal(t, [2]any{a.id, name}, [2]any{records.Rivals[0].ID, records.Rivals[0].Name})
	history := ask(t, w, b.c, b.id, game.ActHistory, int(a.id), page(0, 6, 0), protocol.DuelHistory).History
	require.Len(t, history.Duels, 1)
	assert.Equal(t, [2]any{a.id, name}, [2]any{history.Duels[0].Opponent, history.Duels[0].OpponentName})
	detail := ask(t, w, b.c, b.id, game.ActDuelDetail, int(history.Duels[0].ID), 0, protocol.DuelDetail).Detail
	require.NotNil(t, detail)
	assert.Equal(t, [2]any{a.id, name}, [2]any{detail.Sides[1].Player, detail.Sides[1].Name})

	send(t, b.c, game.ActDirectory, 0, page(0, 10, 0))
	riders := map[int64]string{}
	for _, r := range next(t, b.c, protocol.PlayerDirectory).Directory.Riders {
		riders[r.ID] = r.Name
	}
	assert.Equal(t, name, riders[a.id])
	assert.Equal(t, name, riders[b.id])
	for _, r := range []*challenger{a, b} {
		b.ready()
		send(t, b.c, game.ActDirectoryProfile, int(r.id), 0)
		profile := next(t, b.c, protocol.TrainerProfile).Profile
		require.NotNil(t, profile)
		assert.Equal(t, [2]any{r.id, name}, [2]any{profile.ID, profile.Name})
	}

	a.team([]game.Monster{traded(1, 0, 5)}, nil)
	b.team([]game.Monster{traded(4, 30, 11)}, nil)
	trade := open(t, a, b)
	a.offer(1, trade)
	for _, v := range []*protocol.TradeView{a.view(), b.view()} {
		assert.Equal(t, name, v.Partner.Name)
	}

	w.stop()
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	defer db.Close()
	stored := 0
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM players WHERE name != ''`).Scan(&stored))
	assert.Zero(t, stored, "generated names are never saved")
}
