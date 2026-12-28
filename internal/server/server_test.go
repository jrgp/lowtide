package server

import (
	"context"
	"net/http"
	"net/url"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vmihailenco/msgpack/v5"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

func TestTwoPlayersAndReconnect(t *testing.T) {
	path := filepath.Join(t.TempDir(), "world.db")
	discord := newFakeDiscord(t)
	w := startWorld(t, path, discord)
	a, b := w.login(ana), w.login(ben)
	require.NotEqual(t, a.Value, b.Value, "players must not share a session")
	an, bn := w.dial(a), w.dial(b)
	defer an.CloseNow()
	defer bn.CloseNow()
	as, bs := next(t, an, protocol.State).Player, next(t, bn, protocol.State).Player
	require.NotNil(t, as)
	require.NotNil(t, bs)
	require.NotEqual(t, as.ID, bs.ID)
	assert.Empty(t, as.Party)
	assert.Empty(t, bs.Party)
	send(t, an, game.ActStarter, 0, 0)
	send(t, bn, game.ActStarter, 2, 0)
	verifyStarter := func(p *game.Player, species int) {
		t.Helper()
		require.NotNil(t, p)
		require.Len(t, p.Party, 1)
		assert.Equal(t, species, p.Party[0].Species)
	}
	verifyStarter(next(t, an, protocol.State).Player, 0)
	verifyStarter(next(t, bn, protocol.State).Player, 2)
	send(t, an, game.ActMove, 2, 0)
	var sawName bool
	for {
		m := next(t, bn, protocol.World)
		for _, avatar := range m.Nearby {
			if avatar.ID == as.ID {
				assert.Equal(t, "Ana Lopez", avatar.Name)
				sawName = true
			}
		}
		if len(m.Steps) > 0 && m.Steps[0].X == game.Start.X+1 || len(m.Nearby) > 0 && m.Nearby[0].Pos.X == game.Start.X+1 {
			assert.True(t, sawName)
			require.NotNil(t, m.Pos)
			if len(m.Steps) > 0 {
				assert.Equal(t, as.ID, m.Steps[0].ID)
				assert.Equal(t, 2, m.Steps[0].Dir)
			}
			assert.Equal(t, game.Start, *m.Pos)
			assert.Nil(t, m.Player, "other players' private state is never shared")
			break
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	require.NoError(t, an.Write(ctx, websocket.MessageBinary, []byte{0x93, 0xff}))
	assert.Equal(t, "Invalid gameplay packet.", next(t, an, protocol.Error).Error)
	send(t, an, game.ActBuy, 2, 0)
	assert.NotEmpty(t, next(t, an, protocol.Error).Error, "remote purchase must be rejected")
	send(t, an, game.ActUse, 2, 0)
	assert.NotEmpty(t, next(t, an, protocol.Error).Error, "unowned monster access must be rejected")
	unauth := http.Header{"Origin": []string{"https://unrelated.example"}, "Cookie": {a.Name + "=" + a.Value}}
	_, resp, err := websocket.Dial(ctx, "ws"+w.url[4:]+"/play", &websocket.DialOptions{HTTPHeader: unauth})
	require.Error(t, err, "cross-origin connection")
	require.NotNil(t, resp)
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
	require.NoError(t, an.Write(ctx, websocket.MessageBinary, make([]byte, 128)))
	for {
		_, _, err := an.Read(ctx)
		if err == nil {
			continue
		}
		assert.Equal(t, websocket.StatusMessageTooBig, websocket.CloseStatus(err), "oversized packet: %v", err)
		break
	}
	// B observes removal before A resumes.
	for {
		if m := next(t, bn, protocol.World); len(m.Left) == 1 && m.Left[0] == as.ID {
			break
		}
	}
	rejoined := w.dial(a)
	defer rejoined.CloseNow()
	verifyResume := func(res *game.Player, phase string) {
		t.Helper()
		verifyStarter(res, 0)
		assert.Equal(t, as.ID, res.ID, phase)
		assert.Equal(t, game.Start.X+1, res.Pos.X, phase)
	}
	verifyResume(next(t, rejoined, protocol.State).Player, "reconnect")
	rejoined.CloseNow()
	bn.CloseNow()
	w.stop()

	// Sessions and progress survive a restart, and signing in again finds the same player.
	w = startWorld(t, path, discord)
	restarted := w.dial(a)
	verifyResume(next(t, restarted, protocol.State).Player, "restart")
	restarted.CloseNow()
	fresh := w.dial(w.login(ana))
	defer fresh.CloseNow()
	verifyResume(next(t, fresh, protocol.State).Player, "new sign-in after restart")
}

// Players are keyed by Discord's immutable user ID, never by name, browser or session.
func TestDiscordAccountKeepsOnePlayer(t *testing.T) {
	w := newWorld(t)
	phone := w.dial(w.login(ana))
	defer phone.CloseNow()
	first := next(t, phone, protocol.State).Player
	send(t, phone, game.ActStarter, 1, 0)
	started := next(t, phone, protocol.State).Player
	require.Len(t, started.Party, 1)
	send(t, phone, game.ActStarter, 0, 0)
	assert.NotEmpty(t, next(t, phone, protocol.Error).Error, "a second starter must be refused")
	phone.CloseNow()

	renamed := ana
	renamed.Username, renamed.GlobalName = "ana_tides", "Captain Ana"
	desktop := w.dial(w.login(renamed))
	defer desktop.CloseNow()
	resumed := next(t, desktop, protocol.State).Player
	assert.Equal(t, first.ID, resumed.ID, "a renamed Discord account keeps its player")
	assert.Equal(t, "Ana Lopez", resumed.Name, "the in-game name is chosen once")
	assert.Equal(t, started.Party, resumed.Party, "no duplicate starter")
	assert.Equal(t, started.Money, resumed.Money)
	assert.Equal(t, started.Bag, resumed.Bag, "no duplicate starting items")
	info := w.do(http.MethodGet, "/auth/session", w.login(renamed))
	assert.JSONEq(t, `{"discord":"Captain Ana (@ana_tides)","guest":false}`, body(t, info))

	other := w.dial(w.login(ben))
	defer other.CloseNow()
	bp := next(t, other, protocol.State).Player
	assert.NotEqual(t, first.ID, bp.ID)
	assert.Equal(t, "ben", bp.Name)
	assert.Empty(t, bp.Party, "a different account has independent progress")
	players, err := w.db.Players()
	require.NoError(t, err)
	assert.Len(t, players, 2)
}

func TestConcurrentSignInsCreateOnePlayer(t *testing.T) {
	w := newWorld(t)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			authorize, bound := w.begin()
			code, state := w.discord.approve(authorize, ana)
			assert.Equal(t, http.StatusSeeOther, w.callback(url.Values{"code": {code}, "state": {state}}, bound).StatusCode)
		})
	}
	wg.Wait()
	players, err := w.db.Players()
	require.NoError(t, err)
	assert.Len(t, players, 1)
}

// Switching devices resumes the same rider: one avatar, and the old device can no longer act.
func TestNewestConnectionWins(t *testing.T) {
	w := newWorld(t)
	phoneSession, desktopSession := w.login(ana), w.login(ana)
	observer := w.dial(w.login(ben))
	defer observer.CloseNow()
	next(t, observer, protocol.State)
	send(t, observer, game.ActStarter, 0, 0)
	next(t, observer, protocol.State)

	old := w.dial(phoneSession)
	defer old.CloseNow()
	id := next(t, old, protocol.State).Player.ID
	send(t, old, game.ActStarter, 1, 0)
	next(t, old, protocol.State)
	send(t, old, game.ActMove, 2, 0)
	for m := next(t, old, protocol.World); m.Pos.X != game.Start.X+1; m = next(t, old, protocol.World) {
	}
	replaced := make(chan bool, 1)
	go func() {
		for {
			_, raw, err := old.Read(context.Background())
			if err != nil {
				replaced <- false
				return
			}
			var m protocol.Message
			if msgpack.Unmarshal(raw, &m) == nil && m.Kind == protocol.Replaced {
				replaced <- true
				return
			}
		}
	}()

	replacement := w.dial(desktopSession)
	defer replacement.CloseNow()
	p := next(t, replacement, protocol.State).Player
	assert.Equal(t, id, p.ID)
	assert.Equal(t, game.Start.X+1, p.Pos.X, "the new connection sees the old one's unsaved movement")
	select {
	case ok := <-replaced:
		assert.True(t, ok, "the replaced connection is told why before it closes")
	case <-time.After(3 * time.Second):
		t.Fatal("the replaced connection was not closed")
	}

	// The displaced device's actions go nowhere.
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if raw, err := protocol.Encode(protocol.Intent{Op: game.ActMove, Arg: 2}); assert.NoError(t, err) {
		old.Write(ctx, websocket.MessageBinary, raw)
	}
	time.Sleep(3 * game.StepInterval)
	send(t, replacement, game.ActResync, 0, 0)
	assert.Equal(t, game.Start.X+1, next(t, replacement, protocol.State).Player.Pos.X)

	// The observer never sees two copies of the rider, and still sees the one that moved.
	view := map[int64]protocol.Avatar{}
	for view[id].Pos.X != game.Start.X+1 {
		m := next(t, observer, protocol.World)
		if m.Reset {
			clear(view)
		}
		ids := map[int64]bool{}
		for _, a := range m.Nearby {
			assert.False(t, ids[a.ID], "duplicate avatar %d in one update", a.ID)
			ids[a.ID] = true
			view[a.ID] = a
		}
		for _, step := range m.Steps {
			a, present := view[step.ID]
			require.True(t, present, "a movement delta requires a previous snapshot")
			assert.False(t, ids[step.ID], "duplicate avatar %d in one update", step.ID)
			ids[step.ID] = true
			a.Pos.X, a.Pos.Y, a.Dir = step.X, step.Y, step.Dir
			view[step.ID] = a
		}
		for _, gone := range m.Left {
			delete(view, gone)
		}
	}
	assert.Len(t, view, 1)
	w.s.mu.Lock()
	assert.Len(t, w.s.peers, 2, "one connection per player")
	w.s.mu.Unlock()
}

// Two tabs connecting at once must not both reconnect forever: whichever connection loses is
// told it was replaced, even when the newer one arrives before the older one's handshake ends.
func TestSimultaneousConnectionsTellTheLoser(t *testing.T) {
	w := newWorld(t)
	first, second := w.login(ana), w.login(ana)
	// ending reads c until it is replaced, closes, or stays open past the deadline.
	ending := func(c *websocket.Conn) string {
		ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
		defer cancel()
		for {
			_, raw, err := c.Read(ctx)
			if ctx.Err() != nil {
				return "open"
			}
			if err != nil {
				return "closed"
			}
			var m protocol.Message
			if msgpack.Unmarshal(raw, &m) == nil && m.Kind == protocol.Replaced {
				return "replaced"
			}
		}
	}
	for range 20 {
		var conns [2]*websocket.Conn
		var errs [2]error
		var wg sync.WaitGroup
		for i, session := range []*http.Cookie{first, second} {
			wg.Go(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				h := http.Header{}
				h.Set("Origin", w.url)
				h.Set("Cookie", session.Name+"="+session.Value)
				conns[i], _, errs[i] = websocket.Dial(ctx, "ws"+w.url[4:]+"/play", &websocket.DialOptions{HTTPHeader: h})
			})
		}
		wg.Wait()
		require.NoError(t, errs[0])
		require.NoError(t, errs[1])
		var endings [2]string
		for i, c := range conns {
			wg.Go(func() { endings[i] = ending(c) })
		}
		wg.Wait()
		assert.NotContains(t, endings, "closed", "a replaced connection closed without being told why")
		assert.Contains(t, endings, "open", "one connection stays")
		for _, c := range conns {
			c.CloseNow()
		}
		// Let the server forget the closed connection before the next pair.
		require.Eventually(t, func() bool {
			w.s.mu.Lock()
			defer w.s.mu.Unlock()
			return len(w.s.peers) == 0
		}, 3*time.Second, 10*time.Millisecond)
	}
}

func dial(t *testing.T, url string, c *http.Cookie) *websocket.Conn {
	t.Helper()
	return dialHeader(t, url, c, http.Header{})
}

func dialHeader(t *testing.T, url string, c *http.Cookie, h http.Header) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	h.Set("Origin", url)
	h.Set("Cookie", c.Name+"="+c.Value)
	conn, resp, err := websocket.Dial(ctx, "ws"+url[4:]+"/play", &websocket.DialOptions{HTTPHeader: h})
	require.NoError(t, err, "WebSocket response: %v", resp)
	return conn
}

func next(t *testing.T, c *websocket.Conn, kind int) protocol.Message {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for {
		typ, raw, err := c.Read(ctx)
		require.NoError(t, err)
		var m protocol.Message
		require.Equal(t, websocket.MessageBinary, typ)
		require.NoError(t, msgpack.Unmarshal(raw, &m))
		if m.Kind == kind {
			return m
		}
	}
}

func send(t *testing.T, c *websocket.Conn, op, arg, turn int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	raw, err := protocol.Encode(protocol.Intent{Op: op, Arg: arg, Turn: turn})
	require.NoError(t, err)
	require.NoError(t, c.Write(ctx, websocket.MessageBinary, raw))
}

func BenchmarkReplicate64Moving(b *testing.B) {
	s := New(nil, nil, Config{})
	for i := range 64 {
		p := game.NewPlayer()
		p.ID = int64(i + 1)
		p.Pos = game.Pos{Map: 0, X: 6 + i%16, Y: 5 + i/16}
		p.Party = []game.Monster{{HP: 30}}
		s.peers[p.ID] = &peer{p: p, ws: &websocket.Conn{}, out: make(chan []byte, 1), cancel: func() {}}
	}
	b.ReportAllocs()
	var wire, count int64
	for i := 0; i < b.N; i++ {
		for rider := i % 3; rider < 64; rider += 3 {
			p := s.peers[int64(rider+1)]
			p.p.Pos.Y = 5 + rider/16 + (i/3)%2
			p.p.Dir = 3 * ((i / 3) % 2)
		}
		s.replicate(int64(i+1), nil)
		for _, p := range s.peers {
			select {
			case packet := <-p.out:
				wire += int64(len(packet))
				count++
			default:
			}
		}
	}
	b.ReportMetric(float64(wire)/float64(b.N), "wire-B/tick")
	b.ReportMetric(float64(wire)/float64(count), "wire-B/update")
}

func TestValidOrigin(t *testing.T) {
	for _, bad := range []string{"https://*.example.com", "http://[bogus]:80", "https://example.com/", "example.com", "https://example.com?", "https://example.com/#test"} {
		assert.Error(t, ValidOrigin(bad), "origin %q", bad)
	}
	for _, good := range []string{"https://game.example.com", "http://[::1]:8080", "http://10.0.0.176"} {
		assert.NoError(t, ValidOrigin(good), "origin %q", good)
	}
}
