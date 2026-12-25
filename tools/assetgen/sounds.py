"""Lowtide's sound effects, converted from the CC0 recordings vendored in art/upstream.

SoX decodes each source, mixes it to mono and resamples it to the client's rate. This script
then trims the silence, matches the cues' loudness and fades both ends, so `make` rebuilds
the same files without network access. The sources are recorded in art/manifest.json.

    sounds.py OUT    write every cue as OUT/<name>.wav (for listening outside a build)
"""
import array
import math
import shutil
import subprocess
import sys
import wave
from pathlib import Path

RATE = 22050
UPSTREAM = Path(__file__).resolve().parents[2] / "art" / "upstream"
JUNKALA = "junkala-retro-sfx/"
KENNEY = "kenney-music-jingles/"

# Each cue's source file in art/upstream, chosen for a consistent 8-bit sound.
CUES = {
    "select": JUNKALA + "sfx_menu_move4.wav",
    "back": JUNKALA + "sfx_sounds_pause2_out.wav",
    "error": JUNKALA + "sfx_sounds_error10.wav",
    "encounter": JUNKALA + "sfx_sound_nagger2.wav",
    "trainer": KENNEY + "jingles_NES13.ogg",
    "attack": JUNKALA + "sfx_wpn_sword3.wav",
    "damage": JUNKALA + "sfx_damage_hit8.wav",
    "super": JUNKALA + "sfx_sounds_impact12.wav",
    "weak": JUNKALA + "sfx_damage_hit4.wav",
    "miss": JUNKALA + "sfx_sounds_high2.wav",
    "faint": JUNKALA + "sfx_sounds_falling11.wav",
    "throw": JUNKALA + "sfx_movement_jump4.wav",
    "capture": JUNKALA + "sfx_sounds_fanfare2.wav",
    "break": JUNKALA + "sfx_sounds_impact10.wav",
    "xp": JUNKALA + "sfx_sounds_powerup15.wav",
    "level": JUNKALA + "sfx_sounds_powerup8.wav",
    "victory": JUNKALA + "sfx_sounds_fanfare3.wav",
    "defeat": KENNEY + "jingles_NES00.ogg",
    "badge": JUNKALA + "sfx_sounds_fanfare1.wav",
    "money": JUNKALA + "sfx_coin_double1.wav",
    "heal": JUNKALA + "sfx_sounds_powerup14.wav",
    "door": JUNKALA + "sfx_movement_dooropen3.wav",
}

# Cues cut short, in seconds, and faded out: the trainer trill needn't outlast the battle
# transition.
LENGTH = {"trainer": .6}

# Loudness: each cue's loudest 30 ms is scaled to a window RMS for its kind, so a menu tick
# sits under a hit and no cue jumps out. Peaks are kept well clear of clipping.
QUIET = {"select", "back", "xp", "door", "miss", "attack"}
TARGET, QUIET_TARGET, PEAK = .085, .06, .5
# A resisted hit lands softer than a normal one, and a super-effective one harder.
TRIM = {"weak": .7, "super": 1.2}
# Leading and trailing audio quieter than this fraction of the peak is silence.
FLOOR = .01


def frames(seconds):
    return max(1, round(seconds * RATE))


def decode(path):
    """path's audio as mono float samples at RATE, through SoX."""
    sox = shutil.which("sox")
    if not sox:
        sys.exit("sounds.py: SoX is required to build the sound effects (install sox)")
    raw = subprocess.run([sox, "-D", str(path), "-t", "f32", "-e", "floating-point", "-c", "1", "-",
                          "rate", "-v", str(RATE)], check=True, capture_output=True).stdout
    samples = array.array("f")
    samples.frombytes(raw)
    if sys.byteorder == "big":
        samples.byteswap()
    return samples.tolist()


def trim(samples):
    floor = FLOOR * max(abs(v) for v in samples)
    loud = [i for i, v in enumerate(samples) if abs(v) > floor]
    return samples[loud[0]:loud[-1] + 1]


def shorten(name, samples):
    if name not in LENGTH:
        return samples
    out = samples[:frames(LENGTH[name])]
    fade = frames(.05)
    for i in range(min(fade, len(out))):
        out[-1 - i] *= i / fade
    return out


def normalize(name, samples):
    win = frames(.03)
    loudest = max(math.sqrt(sum(v * v for v in samples[i:i + win]) / win)
                  for i in range(0, max(1, len(samples) - win), win // 3))
    target = (QUIET_TARGET if name in QUIET else TARGET) * TRIM.get(name, 1)
    gain = min(target / loudest, PEAK / max(abs(v) for v in samples))
    out = [v * gain for v in samples]
    fade = min(len(out) // 2, frames(.004))
    for i in range(fade):  # no click at either end
        out[i] *= i / fade
        out[-1 - i] *= i / fade
    return out


def write(root, name, samples):
    pcm = array.array("h", (round(max(-1, min(1, v)) * 32767) for v in samples))
    if sys.byteorder == "big":
        pcm.byteswap()
    with wave.open(str(Path(root) / (name + ".wav")), "wb") as w:
        w.setparams((1, 2, RATE, 0, "NONE", "not compressed"))
        w.writeframes(pcm.tobytes())


def build(root):
    for name, source in CUES.items():
        write(root, name, normalize(name, shorten(name, trim(decode(UPSTREAM / source)))))


if __name__ == "__main__":
    out = Path(sys.argv[1])
    out.mkdir(parents=True, exist_ok=True)
    build(out)
