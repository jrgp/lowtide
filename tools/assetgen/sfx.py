"""Lowtide's original sound effects, synthesized from envelopes, simple FM bells, chords and
filtered noise. Every cue is mono 16-bit 22050 Hz PCM, deterministic and loudness-normalized,
so `make` rebuilds identical files without downloads or third-party samples.

    sfx.py OUT    write every cue as OUT/<name>.wav (for listening outside a build)
"""
import math
import random
import struct
import sys
import wave
from pathlib import Path

RATE = 22050
TAU = math.tau


def note(name):
    """The frequency of a note such as "C5" or "F#4" in equal temperament (A4 = 440 Hz)."""
    steps = {"C": -9, "D": -7, "E": -5, "F": -4, "G": -2, "A": 0, "B": 2}[name[0]]
    rest = name[1:]
    if rest[0] == "#":
        steps, rest = steps + 1, rest[1:]
    elif rest[0] == "b":
        steps, rest = steps - 1, rest[1:]
    return 440 * 2 ** ((steps + 12 * (int(rest) - 4)) / 12)


def frames(seconds):
    return max(1, round(seconds * RATE))


def envelope(i, n, attack, release):
    """Linear attack over `attack` seconds, then an exponential fall to silence by n."""
    a = frames(attack)
    if i < a:
        return i / a
    t = (i - a) / max(1, n - a)
    return math.exp(-release * t) * (1 - t)


def tone(freq, seconds, *, to=None, shape="sine", attack=.004, release=4.0, vibrato=0.0, harmonics=None):
    """A pitched tone gliding exponentially from freq to `to`, with a decaying envelope.
    shape is "sine", "soft" (warm, a few harmonics), "tri" or "reed" (hollow odd harmonics)."""
    n = frames(seconds)
    to = to or freq
    partials = harmonics or {"sine": [(1, 1)], "soft": [(1, 1), (2, .32), (3, .12)],
                             "tri": [(1, 1), (3, -1 / 9), (5, 1 / 25), (7, -1 / 49)],
                             "reed": [(1, 1), (3, .33), (5, .16), (7, .08)]}[shape]
    out, phase = [], 0.0
    for i in range(n):
        f = freq * (to / freq) ** (i / n)
        if vibrato:
            f *= 1 + vibrato * math.sin(TAU * 6 * i / RATE)
        phase += f / RATE
        s = sum(a * math.sin(TAU * k * phase) for k, a in partials if k * f < RATE * .45)
        out.append(s * envelope(i, n, attack, release))
    return out


def bell(freq, seconds, *, ratio=3.5, index=2.2, release=5.0, attack=.002):
    """A two-operator FM bell: bright at the strike, mellowing as the modulation decays."""
    n = frames(seconds)
    out = []
    for i in range(n):
        t = i / RATE
        e = envelope(i, n, attack, release)
        out.append(e * math.sin(TAU * freq * t + index * e * math.sin(TAU * freq * ratio * t)))
    return out


def noise(seconds, freq, *, to=None, band=False, q=.7, attack=.003, release=5.0, seed=1):
    """White noise through a state-variable filter whose cutoff glides from freq to `to` Hz:
    a low-pass, or a band-pass centred there when band is set."""
    rng = random.Random(seed)
    n = frames(seconds)
    out, lp, bp = [], 0.0, 0.0
    to = to or freq
    for i in range(n):
        cutoff = freq * (to / freq) ** (i / n)
        f = 2 * math.sin(math.pi * min(cutoff, RATE * .16) / RATE)
        hp = rng.uniform(-1, 1) - lp - q * bp
        bp += f * hp
        lp += f * bp
        out.append((bp if band else lp) * envelope(i, n, attack, release))
    return out


def mix(*parts):
    """Sum (start seconds, gain, samples) parts into one buffer."""
    n = max(frames(at) + len(s) for at, _, s in parts)
    out = [0.0] * n
    for at, gain, samples in parts:
        o = frames(at)
        for i, v in enumerate(samples):
            out[o + i] += gain * v
    return out


def chord(names, seconds, **kw):
    return mix(*[(0, 1 / len(names), tone(note(name), seconds, **kw)) for name in names])


def arpeggio(names, step, seconds, gain=1.0, voice=None, **kw):
    voice = voice or (lambda f, s: tone(f, s, **kw))
    return [(i * step, gain, voice(note(name), seconds)) for i, name in enumerate(names)]


# Each cue's design. Lengths keep the set near 300 KB: short cues stay under 0.4 s and the
# jingles (victory, defeat, level-up, badge) last about a second at most.
def cues():
    yield "select", mix((0, 1, tone(1046, .06, to=1318, shape="soft", release=6)),
                        (0, .35, tone(2093, .03, release=8)))
    yield "back", mix((0, 1, tone(988, .08, to=659, shape="soft", release=5)))
    yield "error", mix((0, 1, tone(233, .07, shape="reed", release=2)),
                       (.085, 1, tone(207, .08, shape="reed", release=3)))
    yield "attack", noise(.12, 800, to=3200, band=True, q=.9, attack=.05, release=3, seed=2)
    yield "damage", mix((0, 1, tone(150, .12, to=55, release=5)),
                        (0, .8, noise(.05, 1600, to=500, release=4, seed=3)))
    yield "super", mix((0, 1, tone(190, .18, to=50, release=4)),
                       (0, .9, noise(.07, 4500, to=900, release=3, seed=4)),
                       (.012, .45, tone(1400, .06, to=900, shape="soft", release=4)),
                       (.05, .3, bell(1760, .12, ratio=2.01, index=1.2, release=6)))
    yield "weak", mix((0, 1, tone(110, .12, to=70, release=6)),
                      (0, .5, noise(.04, 500, to=250, release=5, seed=5)))
    yield "miss", noise(.14, 3000, to=900, band=True, q=.8, attack=.02, release=4, seed=6)
    yield "faint", mix((0, 1, tone(523, .32, to=147, shape="tri", vibrato=.03, release=2.5)))
    yield "throw", mix((0, 1, tone(520, .18, to=1500, shape="sine", attack=.02, release=2)),
                       (0, .35, noise(.16, 1500, to=3000, band=True, attack=.04, release=3, seed=7)))
    yield "capture", mix((0, .7, noise(.02, 3000, release=6, seed=8)),
                         (0, .5, tone(1975, .04, release=6)),
                         *arpeggio(["C6", "E6", "G6"], .07, .2, .55, voice=lambda f, s: bell(f, s, ratio=2, index=1.4, release=4)),
                         (.21, .7, bell(note("C7"), .26, ratio=2, index=1.2, release=3.5)),
                         (.21, .35, chord(["C5", "G5"], .26, shape="soft", release=3)))
    yield "break", mix((0, .9, noise(.03, 3500, release=4, seed=9)),
                       (0, .7, tone(700, .06, to=220, release=4)),
                       (.08, .7, tone(note("E5"), .09, shape="tri", release=3)),
                       (.17, .7, tone(note("C5"), .11, shape="tri", release=3)))
    yield "xp", mix(*arpeggio(["C6", "E6", "G6"], .035, .07, .7, voice=lambda f, s: bell(f, s, ratio=2, index=.8, release=5)))
    yield "money", mix((0, .8, bell(note("B5"), .07, ratio=3.5, index=1.6, release=3)),
                       (.065, 1, bell(note("E6"), .18, ratio=3.5, index=1.6, release=4)))
    yield "heal", mix(*arpeggio(["C5", "E5", "G5", "C6", "E6"], .05, .18, .6, voice=lambda f, s: mix(
        (0, .5, tone(f, s, shape="soft", attack=.01, release=3)), (0, .5, tone(f * 1.004, s, attack=.01, release=3)))),
        (.2, .4, bell(note("G6"), .18, ratio=2, index=.7, release=4)))
    yield "door", mix((0, .6, noise(.012, 3000, release=5, seed=10)),
                      (.012, .5, tone(1500, .02, release=6)),
                      (.04, 1, noise(.2, 600, to=180, attack=.02, release=3, seed=11)),
                      (.04, .6, tone(95, .14, to=70, attack=.01, release=4)))
    yield "encounter", mix((0, .7, noise(.16, 3000, band=True, q=.5, attack=.03, release=2, seed=12)),
                           *arpeggio(["A4", "C5", "E5", "A5"], .045, .2, .5, shape="soft", release=3),
                           (.18, .45, tone(note("E6"), .2, shape="soft", vibrato=.006, release=3)))
    yield "trainer", mix((0, 1, chord(["A2", "A3", "E4"], .12, shape="reed", release=3)),
                         (.15, 1, chord(["C3", "C4", "G4", "C5"], .27, shape="reed", release=2.5)),
                         (.15, .25, bell(note("C6"), .27, ratio=2, index=1, release=3)))
    yield "level", mix(*arpeggio(["C5", "E5", "G5"], .07, .14, .6, shape="soft", release=3),
                       (.21, .6, chord(["C5", "E5", "G5", "C6"], .34, shape="soft", vibrato=.004, release=2.5)),
                       (.21, .3, bell(note("C7"), .3, ratio=2, index=1, release=4)))
    yield "victory", mix(*arpeggio(["G4", "C5", "E5", "G5"], .08, .14, .55, shape="soft", release=3),
                         (.32, .5, tone(note("E5"), .1, shape="soft", release=3)),
                         (.42, .7, chord(["C5", "E5", "G5", "C6"], .43, shape="soft", vibrato=.004, release=2.2)),
                         (.42, .3, bell(note("G6"), .3, ratio=2, index=1, release=4)))
    yield "defeat", mix(*arpeggio(["G4", "Eb4", "C4"], .16, .2, .6, shape="tri", release=2.5),
                        (.48, .7, chord(["C4", "Eb4", "G3"], .24, shape="tri", vibrato=.008, release=2)))
    yield "badge", mix(*arpeggio(["G4", "C5", "E5", "G5"], .07, .13, .5, shape="soft", release=3),
                       (.28, .55, tone(note("C6"), .12, shape="soft", release=3)),
                       (.4, .7, chord(["C5", "E5", "G5", "C6", "E6"], .56, shape="soft", vibrato=.004, release=2.2)),
                       *[(.4 + i * .06, .25, bell(note(n), .25, ratio=2, index=1.1, release=4))
                         for i, n in enumerate(["G6", "C7", "E7"])])


# Loudness: each cue's loudest 30 ms is scaled to a window RMS for its kind, so a menu tick
# sits under a hit, and no cue jumps out. Peaks are kept well clear of clipping.
QUIET = {"select", "back", "xp", "door", "miss", "attack"}
TARGET, QUIET_TARGET, PEAK = .085, .06, .5
# A resisted hit lands softer than a normal one, and a super-effective one harder.
TRIM = {"weak": .7, "super": 1.2}


def normalize(name, samples):
    win = frames(.03)
    loudest = max(math.sqrt(sum(v * v for v in samples[i:i + win]) / win)
                  for i in range(0, max(1, len(samples) - win), win // 3))
    target = (QUIET_TARGET if name in QUIET else TARGET) * TRIM.get(name, 1)
    gain = min(target / loudest, PEAK / max(abs(v) for v in samples))
    out = [v * gain for v in samples]
    fade = min(len(out), frames(.004))
    for i in range(fade):  # no click at either end
        out[i] *= i / fade
        out[-1 - i] *= i / fade
    return out


def write(root, name, samples):
    pcm = b"".join(struct.pack("<h", round(max(-1, min(1, v)) * 32767)) for v in samples)
    with wave.open(str(Path(root) / (name + ".wav")), "wb") as w:
        w.setparams((1, 2, RATE, 0, "NONE", "not compressed"))
        w.writeframes(pcm)


def build(root):
    for name, samples in cues():
        write(root, name, normalize(name, samples))


if __name__ == "__main__":
    out = Path(sys.argv[1])
    out.mkdir(parents=True, exist_ok=True)
    build(out)
