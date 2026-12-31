package client

import "lowtide/internal/game"

// canTalk is whether Interact has anything to act on for a rider at at facing dir, by the
// server's rules: an NPC or a sign (game.Player.Interacts) on m, the map with its NPCs where
// they stand, or another rider within a tile (Server.talkRider). Riders are those in sight,
// keyed by ID, other than self. A rider's last known tile counts as well as the one it walks
// to, and the server's other condition, that the rider has a monster, isn't known here, so
// the client never refuses an Interact the server would answer.
func canTalk(at game.Pos, dir int, m game.Map, riders map[int64]remoteActor, self int64) bool {
	if (&game.Player{Pos: at, Dir: dir}).Interacts(m) {
		return true
	}
	for id, r := range riders {
		if id != self && (game.Nearby(at, r.Pos, 1) || game.Nearby(at, r.target, 1)) {
			return true
		}
	}
	return false
}
