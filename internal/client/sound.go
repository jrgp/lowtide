package client

import (
	"slices"
	"strconv"

	"lowtide/internal/game"
)

// cueNames are the sound effects tools/assetgen/sounds.py converts from art/upstream, each served as name.wav.
// They are fetched once the first gesture unlocks audio, never before the first frame.
var cueNames = []string{
	"select", "back", "error", "door", "money", "heal",
	"encounter", "trainer", "attack", "damage", "super", "weak", "miss", "faint",
	"throw", "capture", "break", "xp", "level", "victory", "defeat", "badge",
}

// jingles are the longer outcome cues. A menu tick never cuts one short, and a new jingle
// replaces one still playing rather than sounding over it.
var jingles = map[string]bool{"capture": true, "level": true, "victory": true, "defeat": true, "badge": true}

// maxVoices bounds how many cues sound at once, so a click can play over a jingle.
const maxVoices = 3

// voice is a cue that is playing, in the order they started.
type voice struct {
	name    string
	playing bool
}

// evict lists which of the voices to stop before name starts: those finished, the same cue
// (it restarts), other jingles when name is one, and then the oldest non-jingle voices (or,
// failing that, the oldest) until there is room.
func evict(voices []voice, name string) []int {
	var stop []int
	live := 0
	for i, v := range voices {
		if !v.playing || v.name == name || jingles[name] && jingles[v.name] {
			stop = append(stop, i)
		} else {
			live++
		}
	}
	for live >= maxVoices {
		victim := -1
		for i, v := range voices {
			if !slices.Contains(stop, i) && (victim < 0 || jingles[voices[victim].name] && !jingles[v.name]) {
				victim = i
			}
		}
		stop = append(stop, victim)
		live--
	}
	slices.Sort(stop)
	return stop
}

// The sound preferences: a volume step and a mute that keeps it. The header's speaker is
// the quick mute; Settings → Sound steps the volume.
const (
	volumeKey     = "lowtide-volume" // "0", "25", "50", "75" or "100"
	soundKey      = "lowtide-sound"  // "on" or "off": muted, kept from before volume steps
	defaultVolume = 75
)

var volumeSteps = []int{0, 25, 50, 75, 100}

type soundPrefs struct {
	volume int
	muted  bool
}

// loadSoundPrefs reads the saved volume and mute. Riders who only ever chose sound on or
// off keep that choice at the default volume.
func loadSoundPrefs(volume, sound string) soundPrefs {
	p := soundPrefs{volume: defaultVolume, muted: sound == "off"}
	if v, err := strconv.Atoi(volume); err == nil && slices.Contains(volumeSteps, v) {
		p.volume = v
	}
	return p
}

// saved is the preferences as their localStorage values.
func (p soundPrefs) saved() (volume, sound string) {
	sound = "on"
	if p.muted {
		sound = "off"
	}
	return strconv.Itoa(p.volume), sound
}

func (p soundPrefs) silent() bool { return p.muted || p.volume == 0 }

// gain is the players' volume.
func (p soundPrefs) gain() float64 {
	if p.silent() {
		return 0
	}
	return float64(p.volume) / 100
}

// toggled is the header speaker's press: mute, or unmute at the chosen volume (the default
// when the volume was stepped down to Off).
func (p soundPrefs) toggled() soundPrefs {
	if !p.silent() {
		p.muted = true
		return p
	}
	p.muted = false
	if p.volume == 0 {
		p.volume = defaultVolume
	}
	return p
}

// stepped is Settings → Sound's press: the next volume step, unmuted, wrapping from 100%
// to Off.
func (p soundPrefs) stepped() soundPrefs {
	i := slices.Index(volumeSteps, p.volume)
	p.volume, p.muted = volumeSteps[(i+1)%len(volumeSteps)], false
	return p
}

// label is the Sound setting's value.
func (p soundPrefs) label() string {
	switch {
	case p.volume == 0:
		return "Off"
	case p.muted:
		return "Muted (" + strconv.Itoa(p.volume) + "%)"
	}
	return strconv.Itoa(p.volume) + "%"
}

// strikeCue is the sound of a strike landing: a miss, a super-effective or resisted hit,
// an ordinary hit, or nothing when it neither missed nor dealt damage (a technique). hp is
// the target's HP before the strike.
func strikeCue(b game.BattleBeat, hp int) string {
	switch {
	case b.Miss:
		return "miss"
	case b.Element > 0 && b.Element <= len(game.Effect):
		switch game.Effect[b.Element-1][game.Dex[b.Monster.Species].Type] {
		case 200:
			return "super"
		case 50, 0:
			return "weak"
		}
		return "damage"
	case hp > b.Monster.HP:
		return "damage"
	}
	return ""
}

// soundLog is the recent cues for the browser tests' window.lowtideSound() report: those
// asked for while sound was unlocked and on, and those that started playing.
type soundLog struct {
	Requested, Played []string
}

func (l *soundLog) requested(name string) { l.Requested = recent(l.Requested, name) }
func (l *soundLog) played(name string)    { l.Played = recent(l.Played, name) }

func recent(list []string, name string) []string {
	list = append(list, name)
	return list[max(0, len(list)-64):]
}
