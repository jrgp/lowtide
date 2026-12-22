package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vmihailenco/msgpack/v5"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
	"lowtide/internal/storage"
)

func TestTwoPlayersAndReconnect(t *testing.T) {
	path := filepath.Join(t.TempDir(), "world.db")
	start := func() (*httptest.Server, func()) {
		db, err := storage.Open(path)
		require.NoError(t, err)
		s := New(db, nil, "")
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { s.Run(ctx); close(done) }()
		ts := httptest.NewServer(s.Handler())
		return ts, func() { cancel(); <-done; ts.Close(); db.Close() }
	}
	ts, stop := start()
	defer func() { stop() }()
	a := join(t, ts.URL)
	b := join(t, ts.URL)
	verifyCookie := func(c *http.Cookie) {
		t.Helper()
		assert.False(t, c.Secure)
		assert.True(t, c.HttpOnly)
		assert.Equal(t, http.SameSiteLaxMode, c.SameSite)
		assert.Len(t, c.Value, 64)
	}
	verifyCookie(a)
	verifyCookie(b)
	require.NotEqual(t, a.Value, b.Value, "profiles must not share a session")
	an, bn := dial(t, ts.URL, a), dial(t, ts.URL, b)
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
	for {
		m := next(t, bn, protocol.World)
		if len(m.Nearby) > 0 && m.Nearby[0].Pos.X == game.Start.X+1 {
			require.NotNil(t, m.Pos)
			assert.Equal(t, as.ID, m.Nearby[0].ID)
			assert.Equal(t, game.Start, *m.Pos)
			assert.Nil(t, m.Player)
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
	unauth := http.Header{"Origin": []string{"https://unrelated.example"}}
	_, resp, err := websocket.Dial(ctx, "ws"+ts.URL[4:]+"/play", &websocket.DialOptions{HTTPHeader: unauth})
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
	// B observes removal before A resumes its former identity.
	for {
		if m := next(t, bn, protocol.World); len(m.Left) == 1 && m.Left[0] == as.ID {
			break
		}
	}
	rejoined := dial(t, ts.URL, a)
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
	stop()
	ts, stop = start()
	restarted := dial(t, ts.URL, a)
	defer restarted.CloseNow()
	verifyResume(next(t, restarted, protocol.State).Player, "restart")
}

func join(t *testing.T, url string) *http.Cookie {
	t.Helper()
	return postSession(t, url, nil)
}

func postSession(t *testing.T, url string, existing *http.Cookie) *http.Cookie {
	t.Helper()
	c := http.Client{Timeout: 3 * time.Second}
	req, err := http.NewRequest(http.MethodPost, url+"/session", nil)
	require.NoError(t, err)
	req.Header.Set("Origin", url)
	if existing != nil {
		req.AddCookie(existing)
	}
	resp, err := c.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusNoContent, resp.StatusCode)
	cookies := resp.Cookies()
	require.Len(t, cookies, 1)
	return cookies[0]
}

// A returning browser keeps its rider, and an older Strict cookie is re-issued as Lax.
func TestSessionReissuesKnownRider(t *testing.T) {
	db, err := storage.Open(filepath.Join(t.TempDir(), "world.db"))
	require.NoError(t, err)
	defer db.Close()
	ts := httptest.NewServer(New(db, nil, "").Handler())
	defer ts.Close()
	first := join(t, ts.URL)
	legacy := &http.Cookie{Name: first.Name, Value: first.Value, SameSite: http.SameSiteStrictMode}
	again := postSession(t, ts.URL, legacy)
	assert.Equal(t, first.Value, again.Value, "a known rider must keep its token")
	assert.Equal(t, http.SameSiteLaxMode, again.SameSite)
	assert.Equal(t, 365*86400, again.MaxAge)
	stale := &http.Cookie{Name: first.Name, Value: strings.Repeat("ab", 32)}
	assert.NotEqual(t, stale.Value, postSession(t, ts.URL, stale).Value, "an unknown token starts a new rider")
}

// A phone that wakes up or reopens the page must not be locked out by its earlier connection.
func TestNewestConnectionWins(t *testing.T) {
	db, err := storage.Open(filepath.Join(t.TempDir(), "world.db"))
	require.NoError(t, err)
	defer db.Close()
	s := New(db, nil, "")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	cookie := join(t, ts.URL)
	old := dial(t, ts.URL, cookie)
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

	replacement := dial(t, ts.URL, cookie)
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
}

func dial(t *testing.T, url string, c *http.Cookie) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	h := http.Header{}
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
	s := New(nil, nil, "")
	for i := range 64 {
		p := game.NewPlayer()
		p.ID = int64(i + 1)
		p.Pos = game.Pos{Map: 0, X: 6 + i%16, Y: 5 + i/16}
		p.Party = []game.Monster{{HP: 30}}
		s.peers[p.ID] = &peer{p: p, out: make(chan []byte, 1), cancel: func() {}}
	}
	b.ReportAllocs()
	var wire, count int64
	for i := 0; i < b.N; i++ {
		p := s.peers[int64(1+i%64)]
		p.p.Dir = (p.p.Dir + 1) % 4
		s.replicate()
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
	for _, good := range []string{"", "https://game.example.com", "http://[::1]:8080"} {
		assert.NoError(t, ValidOrigin(good), "origin %q", good)
	}
}

func TestSecureSession(t *testing.T) {
	db, err := storage.Open(filepath.Join(t.TempDir(), "world.db"))
	require.NoError(t, err)
	defer db.Close()
	s := New(db, nil, "https://game.example.com")
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/session", nil)
	r.Header.Set("Origin", "https://game.example.com")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	resp := w.Result()
	defer resp.Body.Close()
	_, err = io.Copy(io.Discard, resp.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusNoContent, resp.StatusCode)
	cookies := resp.Cookies()
	require.Len(t, cookies, 1)
	assert.True(t, cookies[0].Secure)
}
