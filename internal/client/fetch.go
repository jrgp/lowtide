//go:build js && wasm

package client

import (
	"errors"
	"fmt"
	"syscall/js"
	"time"

	"lowtide/internal/game"
)

func await(p js.Value) (js.Value, error) {
	type outcome struct {
		value js.Value
		err   error
	}
	ch := make(chan outcome, 1)
	ok := js.FuncOf(func(_ js.Value, args []js.Value) any { ch <- outcome{value: args[0]}; return nil })
	bad := js.FuncOf(func(_ js.Value, args []js.Value) any {
		ch <- outcome{err: fmt.Errorf("%s", args[0].Call("toString").String())}
		return nil
	})
	defer ok.Release()
	defer bad.Release()
	p.Call("then", ok, bad)
	r := <-ch
	return r.value, r.err
}

var errSignedOut = errors.New("signed out")

// signIn leaves the game for the sign-in page, which the server shows without a session.
func signIn() { js.Global().Get("location").Call("replace", "/") }

// linkDiscord leaves the game to sign in with Discord, which links this guest's rider.
func linkDiscord() { js.Global().Get("location").Call("assign", "/auth/discord/login") }

// knownMap reports whether this build has map id. The client draws and predicts with its
// own copy of game.World, so a map it lacks means the server was upgraded while the page
// stayed open; reloading fetches the matching client.
func knownMap(id int) bool {
	if id >= 0 && id < len(game.World) {
		return true
	}
	js.Global().Get("location").Call("reload")
	return false
}

func fetch(path, method string, expected int) ([]byte, error) {
	controller := js.Global().Get("AbortController").New()
	timer := time.AfterFunc(8*time.Second, func() { controller.Call("abort") })
	defer timer.Stop()
	resp, err := await(js.Global().Call("fetch", path, map[string]any{
		"method": method, "credentials": "same-origin", "signal": controller.Get("signal"),
	}))
	if err != nil {
		return nil, err
	}
	code := resp.Get("status").Int()
	if code == 401 {
		return nil, errSignedOut
	}
	if code != expected {
		return nil, fmt.Errorf("%s: HTTP %d", path, code)
	}
	if expected == 204 {
		return nil, nil
	}
	buf, err := await(resp.Call("arrayBuffer"))
	if err != nil {
		return nil, err
	}
	view := js.Global().Get("Uint8Array").New(buf)
	raw := make([]byte, view.Get("length").Int())
	js.CopyBytesToGo(raw, view)
	return raw, nil
}
