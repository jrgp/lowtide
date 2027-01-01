package client

import "time"

// emoteShown is how long a rider's emote bubble stays up.
const emoteShown = 5 * time.Second

type bubble struct {
	emote, m int
	until    time.Time
}

// bubbles holds the one emote bubble each rider, or NPC (npcBubble), on the viewer's map is
// showing.
type bubbles map[int64]bubble

// npcBubble is the key of NPC n's bubble, its index in game.Map.NPCs, apart from riders' IDs.
func npcBubble(n int) int64 { return -1 - int64(n) }

// show puts emote over rider on map m from now, replacing any bubble they had.
func (b *bubbles) show(rider int64, emote, m int, now time.Time) {
	if *b == nil {
		*b = bubbles{}
	}
	(*b)[rider] = bubble{emote, m, now.Add(emoteShown)}
}

// emote is the emote rider shows on map m at now.
func (b bubbles) emote(rider int64, m int, now time.Time) (int, bool) {
	e, ok := b[rider]
	if !ok || e.m != m || !now.Before(e.until) {
		return 0, false
	}
	return e.emote, true
}

// expire forgets bubbles that are no longer shown at now.
func (b bubbles) expire(now time.Time) {
	for id, e := range b {
		if !now.Before(e.until) {
			delete(b, id)
		}
	}
}

// leave forgets the bubble of a rider who left the viewer's map or view.
func (b bubbles) leave(rider int64) { delete(b, rider) }

// moved forgets bubbles from maps other than m, where the viewer now is.
func (b bubbles) moved(m int) {
	for id, e := range b {
		if e.m != m {
			delete(b, id)
		}
	}
}
