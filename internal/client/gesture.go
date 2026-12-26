package client

import (
	"image"
	"slices"
)

type command struct {
	name    string
	op, arg int
	// turn replaces the rider's turn number for history requests, which carry a page query.
	turn int
}

func named(name string) command           { return command{name: name} }
func action(op, arg int) command          { return command{op: op, arg: arg} }
func choice(name string, arg int) command { return command{name: name, arg: arg} }

type button struct {
	box image.Rectangle
	command
}

// buttonAt is the button at pt, the last added where buttons overlap, or none.
func buttonAt(buttons []button, pt image.Point) button {
	for n := len(buttons) - 1; n >= 0; n-- {
		if pt.In(buttons[n].box) {
			return buttons[n]
		}
	}
	return button{}
}

// pressTarget is the button a touch or click at pt starts on. The interface can change
// between the frame the player saw and the update that reads the press, as when a battle
// message reads on by itself and the battle menu replaces Continue. So a press starts on a
// button only if the same button is under it in shown, the buttons on screen, and in now,
// the interface's buttons at the time of the press.
func pressTarget(shown, now []button, pt image.Point) button {
	if b := buttonAt(now, pt); b == buttonAt(shown, pt) {
		return b
	}
	return button{}
}

// outlasts is whether a press held on b may still activate it, which it may only while b
// stays in the interface. A press whose button went away, even if the same button comes
// back while it's held, never activates what's there after the change.
func outlasts(b button, now []button) bool {
	return slices.Contains(now, b)
}
