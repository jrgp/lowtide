package client

import (
	"slices"
	"strconv"
)

// commonCues are the sound effects outside a move's own: menus, the world, battle results and
// the layers over a strike. tools/assetgen/sounds.py converts each from art/upstream and
// the server serves it as name.mp3. They are fetched once the first gesture unlocks audio,
// never before the first frame; a battle's move sounds are fetched as it starts.
var commonCues = []string{
	"select", "back", "error", "door", "money", "heal",
	"encounter", "trainer", "faint", "throw", "capture", "break", "xp", "level", "victory", "defeat", "badge",
	"super", "weak", "crit", "miss", "quick",
	"burn", "toxic", "sleep", "drain", "recoil", "blur", "buff", "guard", "haste", "focus", "cure",
}

// allCues is every cue the client can play.
func allCues() []string {
	out := slices.Clone(commonCues)
	for _, family := range elementSounds {
		out = append(out, family+"-light", family, family+"-heavy")
	}
	for _, cue := range moveOverrides {
		if !slices.Contains(out, cue) {
			out = append(out, cue)
		}
	}
	return out
}

// jingles are the longer outcome cues. A menu tick never cuts one short, and a new jingle
// replaces one still playing rather than sounding over it; web/sound.js applies this when
// it starts a cue, with at most three sounding at once.
var jingles = map[string]bool{"capture": true, "level": true, "victory": true, "defeat": true, "badge": true}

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

// soundLog is the recent cues for the browser tests' window.lowtideSound() report: those
// asked for while sound was unlocked and on. web/sound.js reports those that started.
type soundLog struct {
	Requested []string
}

func (l *soundLog) requested(name string) { l.Requested = recent(l.Requested, name) }

func recent(list []string, name string) []string {
	list = append(list, name)
	return list[max(0, len(list)-64):]
}
