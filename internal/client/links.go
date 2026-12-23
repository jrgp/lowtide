//go:build js && wasm

package client

import "syscall/js"

// linkPages are the pages that link buttons open in a new tab, with their link text.
var linkPages = map[string][2]string{
	"docs":    {"/docs", helpLabel},
	"credits": {"/credits", "Artwork credits"},
}

// syncLinks lays real links over the link buttons on the canvas so the game stays open
// and connected. Browsers, Safari in particular, only open a new tab from within a click
// or key handler, which Ebitengine's update loop is not, so the page opens them: a click
// or tap lands on the link itself, and Enter on a focused link button is handled by the
// page's key handler.
func (c *client) syncLinks() {
	i := &c.input
	size := c.layout.bounds.Size()
	args := []any{"", size.X, size.Y}
	for n, b := range i.buttons {
		page, ok := linkPages[b.name]
		if !ok {
			continue
		}
		if n == i.focus && !c.streakOpen && len(c.view.steps) == 0 {
			args[0] = page[0]
		}
		args = append(args, page[0], page[1], b.box.Min.X, b.box.Min.Y, b.box.Dx(), b.box.Dy())
	}
	if len(args) == 3 && !c.linksVisible {
		return
	}
	c.linksVisible = len(args) > 3
	js.Global().Get("lowtideLinks").Call("sync", args...)
}
