package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/vmihailenco/msgpack/v5"
	"lowtide/internal/game"
	"lowtide/internal/protocol"
	"lowtide/internal/storage"
)

func TestTwoPlayersAndReconnect(t *testing.T) {
	path := filepath.Join(t.TempDir(), "world.db")
	start := func() (*httptest.Server, func()) {
		db, err := storage.Open(path)
		if err != nil {
			t.Fatal(err)
		}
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
		if c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || len(c.Value) != 64 {
			t.Fatalf("unexpected cookie attributes: %+v", c)
		}
	}
	verifyCookie(a)
	verifyCookie(b)
	if a.Value == b.Value {
		t.Fatal("profiles share a session")
	}
	an, bn := dial(t, ts.URL, a), dial(t, ts.URL, b)
	defer an.CloseNow()
	defer bn.CloseNow()
	as, bs := next(t, an, protocol.State).Player, next(t, bn, protocol.State).Player
	if as.ID == bs.ID || len(as.Party) != 0 || len(bs.Party) != 0 {
		t.Fatal("incorrect initial snapshots")
	}
	send(t, an, game.ActStarter, 0, 0)
	send(t, bn, game.ActStarter, 2, 0)
	if next(t, an, protocol.State).Player.Party[0].Species != 0 || next(t, bn, protocol.State).Player.Party[0].Species != 2 {
		t.Fatal("starters not isolated")
	}
	send(t, an, game.ActMove, 2, 0)
	for {
		m := next(t, bn, protocol.World)
		if len(m.Nearby) > 0 && m.Nearby[0].Pos.X == game.Start.X+1 {
			if m.Nearby[0].ID != as.ID || *m.Pos != game.Start || m.Player != nil {
				t.Fatalf("incorrect multiplayer delta: %+v", m)
			}
			break
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := an.Write(ctx, websocket.MessageBinary, []byte{0x93, 0xff}); err != nil {
		t.Fatal(err)
	}
	if next(t, an, protocol.Error).Error != "Invalid gameplay packet." {
		t.Fatal("invalid packet not rejected")
	}
	send(t, an, game.ActBuy, 2, 0)
	if next(t, an, protocol.Error).Error == "" {
		t.Fatal("remote purchase not rejected")
	}
	send(t, an, game.ActUse, 2, 0)
	if next(t, an, protocol.Error).Error == "" {
		t.Fatal("unowned monster access not rejected")
	}
	unauth := http.Header{"Origin": []string{"https://unrelated.example"}}
	_, resp, err := websocket.Dial(ctx, "ws"+ts.URL[4:]+"/play", &websocket.DialOptions{HTTPHeader: unauth})
	if err == nil || resp == nil || resp.StatusCode != 403 {
		t.Fatalf("cross-origin connection not rejected: %v %v", resp, err)
	}
	if err := an.Write(ctx, websocket.MessageBinary, make([]byte, 128)); err != nil {
		t.Fatal(err)
	}
	for {
		_, _, err := an.Read(ctx)
		if err == nil {
			continue
		}
		if websocket.CloseStatus(err) != websocket.StatusMessageTooBig {
			t.Fatalf("oversized packet result: %v", err)
		}
		break
	}
	// B observes removal before A resumes its former identity.
	for {
		if m := next(t, bn, protocol.World); len(m.Left) == 1 && m.Left[0] == as.ID {
			break
		}
	}
	rejoined := dial(t, ts.URL, a)
	res := next(t, rejoined, protocol.State).Player
	if res.ID != as.ID || res.Pos.X != game.Start.X+1 || res.Party[0].Species != 0 {
		t.Fatalf("reconnect: %+v", res)
	}
	rejoined.CloseNow()
	bn.CloseNow()
	stop()
	ts, stop = start()
	restarted := dial(t, ts.URL, a)
	defer restarted.CloseNow()
	res = next(t, restarted, protocol.State).Player
	if res.ID != as.ID || res.Pos.X != game.Start.X+1 || res.Party[0].Species != 0 {
		t.Fatalf("restart: %+v", res)
	}
}

func join(t *testing.T, url string) *http.Cookie {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	c := http.Client{Jar: jar, Timeout: 3 * time.Second}
	req, err := http.NewRequest(http.MethodPost, url+"/session", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", url)
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || len(resp.Cookies()) != 1 {
		t.Fatalf("session: %s", resp.Status)
	}
	return resp.Cookies()[0]
}

func dial(t *testing.T, url string, c *http.Cookie) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	h := http.Header{}
	h.Set("Origin", url)
	h.Set("Cookie", c.Name+"="+c.Value)
	conn, resp, err := websocket.Dial(ctx, "ws"+url[4:]+"/play", &websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		t.Fatalf("dial: %v %v", resp, err)
	}
	return conn
}

func next(t *testing.T, c *websocket.Conn, kind int) protocol.Message {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for {
		typ, raw, err := c.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var m protocol.Message
		if typ != websocket.MessageBinary {
			t.Fatalf("unexpected frame %v", typ)
		}
		if err := msgpack.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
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
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Write(ctx, websocket.MessageBinary, raw); err != nil {
		t.Fatal(err)
	}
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
		if err := ValidOrigin(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, good := range []string{"", "https://game.example.com", "http://[::1]:8080"} {
		if err := ValidOrigin(good); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
}

func TestSecureSession(t *testing.T) {
	db, err := storage.Open(filepath.Join(t.TempDir(), "world.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := New(db, nil, "https://game.example.com")
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/session", nil)
	r.Header.Set("Origin", "https://game.example.com")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	resp := w.Result()
	defer resp.Body.Close()
	_, err = io.Copy(io.Discard, resp.Body)
	if err != nil && !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	if resp.StatusCode != 204 || len(resp.Cookies()) != 1 || !resp.Cookies()[0].Secure {
		t.Fatalf("production cookie: %v %v", resp.StatusCode, resp.Cookies())
	}
}
