//go:build js && wasm

package client

import (
	"fmt"
	"syscall/js"
	"time"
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
	if code := resp.Get("status").Int(); code != expected {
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
