package protocol

import (
	"bytes"
	"errors"
	"io"
	"unicode/utf8"

	"github.com/vmihailenco/msgpack/v5"
	"lowtide/internal/game"
)

const MaxIntent = 32
const MaxPacket = MaxIntent + 4 // A nickname string can contain 32 bytes plus array, opcode and str8 headers.

const Probe = game.ActDecline + 1

// Seq is a connection-local movement sequence (zero for legacy movement).
// Probe echoes Arg.
type Intent struct {
	Op, Arg, Turn, Seq, Match int
	Nickname                  string
}

func Encode(i Intent) ([]byte, error) {
	if i.Op == game.ActNickname {
		return msgpack.Marshal([2]any{i.Op, i.Nickname})
	}
	if i.Seq != 0 {
		return msgpack.Marshal([4]int{i.Op, i.Arg, i.Turn, i.Seq})
	}
	if i.Match != 0 {
		return msgpack.Marshal([4]int{i.Op, i.Arg, i.Turn, i.Match})
	}
	return msgpack.Marshal([3]int{i.Op, i.Arg, i.Turn})
}

func Decode(raw []byte) (Intent, error) {
	bad := errors.New("invalid gameplay packet")
	if len(raw) >= 3 && len(raw) <= MaxPacket && raw[0] == 0x92 && raw[1] == game.ActNickname {
		var size, start int
		switch {
		case raw[2] >= 0xa0 && raw[2] <= 0xbf:
			size, start = int(raw[2]&31), 3
		case raw[2] == 0xd9 && len(raw) >= 4:
			size, start = int(raw[3]), 4
		default:
			return Intent{}, bad
		}
		if size > game.MaxNicknameBytes || len(raw) != start+size || !utf8.Valid(raw[start:]) {
			return Intent{}, bad
		}
		return Intent{Op: game.ActNickname, Nickname: string(raw[start:])}, nil
	}
	if len(raw) == 0 || len(raw) > MaxIntent || raw[0] != 0x93 && raw[0] != 0x94 {
		return Intent{}, bad
	}
	dec := msgpack.NewDecoder(bytes.NewReader(raw[1:]))
	var fields [4]int
	for i := range int(raw[0] - 0x90) {
		code, err := dec.PeekCode()
		if err != nil || !(code <= 0x7f || code >= 0xcc && code <= 0xd3) {
			return Intent{}, bad
		}
		value, err := dec.DecodeInt64()
		if err != nil || value < 0 || value > 1<<31-1 {
			return Intent{}, bad
		}
		fields[i] = int(value)
	}
	if _, err := dec.PeekCode(); err != io.EOF || fields[0] < game.ActMove ||
		fields[0] > game.ActEmote || fields[0] == game.ActNickname ||
		fields[0] == game.ActResetNickname && (fields[1] != 0 || fields[2] != 0) {
		return Intent{}, bad
	}
	i := Intent{Op: fields[0], Arg: fields[1], Turn: fields[2]}
	if raw[0] == 0x94 {
		if fields[3] == 0 {
			return Intent{}, bad
		}
		switch i.Op {
		case game.ActMove:
			i.Seq = fields[3]
		case game.ActAttack, game.ActSwitch, game.ActFlee:
			i.Match = fields[3]
		default:
			return Intent{}, bad
		}
	}
	return i, nil
}

const (
	State = iota + 1
	World
	Error
	Invite
	// Replaced is the last message on a connection superseded by the same rider
	// connecting elsewhere; the client waits for the player instead of reconnecting.
	Replaced
	ProbeReply
	OnlineList
	Interaction
	TrainerProfile
	BattleRecord
	DuelHistory
	DuelDetail
	PlayerDirectory
	GameplayStreak
	TrainerName
	// Trade is a monster trade's current state; a nil Trade with Error ends it.
	Trade
	// Emote is a rider, or an NPC (NPCEmote), on the recipient's map showing one of game.Emotes.
	Emote
	// UpdateRequired is the only message on a connection from a page running an older
	// client build than the server's; the page reloads to fetch the current one.
	UpdateRequired
)

type NameChange struct {
	ID   int64
	Name string
}

// PageQuery asks for one page of duel history. It travels in an intent's Turn as
// Page<<8 | Size<<2 | Option, where Option is a rival order or a result filter.
type PageQuery struct{ Page, Size, Option int }

const MaxPageSize = 12

func (q PageQuery) Turn() int { return q.Page<<8 | q.Size<<2 | q.Option }

func ParsePage(turn int) PageQuery {
	return PageQuery{Page: turn >> 8, Size: min(MaxPageSize, max(1, turn>>2&63)), Option: turn & 3}
}

// History result filters.
const (
	AllResults = iota
	Wins
	Losses
	Draws
)

// RecordPage is a player's own battle record with one page of their rivals.
type RecordPage struct {
	Record game.DuelRecord
	// Earlier are totals from before duels were recorded individually.
	Earlier game.DuelStats `msgpack:",omitempty"`
	Rivals  []game.Rival   `msgpack:",omitempty"`
	Query   PageQuery
	More    bool `msgpack:",omitempty"`
}

// HistoryPage is one page of a player's duels, either all of them or, with Rival, those
// against one opponent along with the head-to-head record.
type HistoryPage struct {
	Rival *game.Rival      `msgpack:",omitempty"`
	Duels []game.DuelEntry `msgpack:",omitempty"`
	Query PageQuery
	More  bool `msgpack:",omitempty"`
}

type MoveAck struct {
	Seq      int
	Rejected int
	ServerUS int64 // Time from WebSocket receipt through movement processing (includes tick wait).
}

type Avatar struct {
	_msgpack   struct{} `msgpack:",omitempty"`
	ID         int64
	Name       string
	Pos        game.Pos
	Dir        int
	Appearance int
	Battling   bool
}

// AvatarStep is sent only within the recipient's current map.
type AvatarStep struct {
	_msgpack  struct{} `msgpack:",as_array"`
	ID        int64
	X, Y, Dir int
}

type Presence struct {
	ID                      int64
	Name                    string
	Appearance, Map, Badges int
	Battling                bool
	Online                  bool  `msgpack:",omitempty"`
	LastSeen                int64 `msgpack:",omitempty"` // Unix milliseconds; zero means unknown.
}

type DirectoryPage struct {
	Riders []Presence `msgpack:",omitempty"`
	Query  PageQuery
	More   bool `msgpack:",omitempty"`
}

type Profile struct {
	Presence
	Caught int
	Seen   int `msgpack:",omitempty"`
	Places int `msgpack:",omitempty"`
	// Record is the rider's public lifetime totals. Rivalry is the viewer's record against
	// them, present once they have dueled.
	Record  game.DuelRecord
	Rivalry *game.DuelRecord `msgpack:",omitempty"`
}

type Challenge struct {
	Rider       Presence
	ID          int
	Outgoing    bool
	RemainingMS int64
	// Trade marks an invitation to trade monsters rather than to duel.
	Trade bool `msgpack:",omitempty"`
}

// TradeView is a monster trade as one rider sees it. Mine and Theirs are the two offers,
// nil until chosen; Confirmed is whether this rider and the partner have confirmed this
// exact pair, which Rev numbers. Confirmations carry Rev, so any change of either offer
// voids them.
type TradeView struct {
	ID        int
	Rev       int
	Partner   Presence
	Initiator bool          `msgpack:",omitempty"`
	Mine      *game.Monster `msgpack:",omitempty"`
	Theirs    *game.Monster `msgpack:",omitempty"`
	Confirmed [2]bool
}

// EmoteBubble is rider Rider showing game.Emotes[Emote] on map Map.
type EmoteBubble struct {
	_msgpack   struct{} `msgpack:",as_array"`
	Rider      int64
	Emote, Map int
}

type Message struct {
	_msgpack struct{} `msgpack:",omitempty"`
	Kind     int
	Player   *game.Player
	Pos      *game.Pos
	Dir      int
	Nearby   []Avatar
	Steps    []AvatarStep
	Left     []int64
	// NPCs are the patrolling NPCs of the recipient's map that stepped or turned, with the
	// NPC's index in game.Map.NPCs as the ID. A Reset lists every one where it stands.
	NPCs   []AvatarStep
	Reset  bool
	Visits uint64
	Result *game.Result
	Error  string
	// Speaker is who says Error when an NPC turns an action down (game.Speech).
	Speaker   string `msgpack:",omitempty"`
	Move      *MoveAck
	ProbeID   int
	Online    int
	Riders    []Presence
	Profile   *Profile
	Challenge *Challenge
	Tick      int64
	Records   *RecordPage        `msgpack:",omitempty"`
	History   *HistoryPage       `msgpack:",omitempty"`
	Detail    *game.DuelDetail   `msgpack:",omitempty"`
	Directory *DirectoryPage     `msgpack:",omitempty"`
	Streak    *game.StreakStatus `msgpack:",omitempty"`
	Name      *NameChange        `msgpack:",omitempty"`
	Trade     *TradeView         `msgpack:",omitempty"`
	Emote     *EmoteBubble       `msgpack:",omitempty"`
	// NPCEmote is an NPC on the recipient's map showing an emote (game.Beckons), in an Emote
	// message without Emote; its Rider is the NPC's index in game.Map.NPCs. EmoteBubble is
	// encoded as an array, which older clients can't decode with another field, so NPCs
	// have this field of their own, which those clients skip.
	NPCEmote *EmoteBubble `msgpack:",omitempty"`
}
