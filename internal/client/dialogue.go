package client

// line is the text in the dialogue box, who says it, and the map it was said on.
type line struct {
	// speaker is an NPC's name from the game's content, "Sign", or empty for a system
	// message such as a purchase, a catch or an error.
	speaker, text string
	place         int
}

// systemHeading heads lines that nobody says.
const systemHeading = "Notice"

// on is the line as seen on map m: a line ends when the rider leaves the map it was said on,
// so a speaker never follows the rider somewhere else.
func (l line) on(m int) line {
	if l.place != m {
		return line{}
	}
	return l
}

// heading is the dialogue box's title for l: whoever says it, "Notice" for system messages,
// and otherwise idle, the place itself.
func (l line) heading(place string) string {
	switch {
	case l.text == "":
		return place
	case l.speaker != "":
		return l.speaker
	default:
		return systemHeading
	}
}
