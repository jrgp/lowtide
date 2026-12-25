"""Lowtide's sound effects, converted from the CC0 recordings vendored in art/upstream.

SoX decodes each source, mixes it to mono, resamples it and applies any per-cue effect (a
pitch shift for a lighter variant). This script then trims it so the moment that matters
comes right after the start, cuts it to length, matches loudness across cues and fades both
ends; LAME encodes the result as MP3 for the browser's Web Audio to decode. `make` rebuilds
the same files without network access. The sources are recorded in art/manifest.json.

    sounds.py OUT    write every cue as OUT/<name>.mp3 (for listening outside a build)
"""
import array
import math
import shutil
import subprocess
import sys
from dataclasses import dataclass
from pathlib import Path

RATE = 44100
UPSTREAM = Path(__file__).resolve().parents[2] / "art" / "upstream"

# Loudness of a cue's loudest 30 ms, so a menu tick sits under a hit and no cue jumps out.
UI, LAYER, HIT, JINGLE = .05, .065, .085, .075
PEAK = .6  # headroom for the MP3 encoder and up to three overlapping cues
# Leading and trailing audio quieter than this fraction of the peak is silence.
FLOOR = .01


@dataclass(frozen=True)
class Cue:
    source: str  # path under art/upstream
    level: float = HIT
    length: float | None = None  # longest kept, in seconds, ending in a fade-out
    # Seconds kept before the sound's loudest moment; None keeps everything after the leading
    # silence. A move's sound starts with its battle step, so its hit should land about when
    # the attacker reaches the target, 0.1-0.2 s in.
    onset: float | None = None
    effects: tuple = ()  # extra SoX effects, such as ("pitch", "300")


K_IMPACT = "kenney-impact-sounds/"
K_UI = "kenney-interface-sounds/"
K_DIGITAL = "kenney-digital-audio/"
K_RPG = "kenney-rpg-audio/"
K_JINGLE = "kenney-music-jingles/"
COMBAT = "combat-150-cc0/"
WATER = "rubberduck-water-splash-slime/"
RPG = "rubberduck-rpg-sfx/"
SFX = "rubberduck-100-sfx/"
SFX2 = "rubberduck-100-sfx-2/"
SWISH = "artisticdude-swishes/"
FLAME = "themightyglider-catching-fire/"
CURE = "someoneman-cure-magic/"
MAGIC = "jaggedstone-magic-spells/"
DRAIN = "qubodup-power-drain/"
ICE = "ignasd-ice-shatters/"
ZAP = "faxcorp-electricity/"

CUES = {
    # Menus and the world.
    "select": Cue(K_UI + "select_003.ogg", UI),
    "back": Cue(K_UI + "back_002.ogg", UI),
    "error": Cue(K_UI + "error_006.ogg", UI),
    "door": Cue(K_RPG + "doorOpen_1.ogg", UI, .6),
    "money": Cue(RPG + "item_coins_02.ogg", LAYER, .6),
    "heal": Cue(CURE + "Cure2.wav", LAYER, 1.2),
    # Battle flow and results.
    "encounter": Cue(K_JINGLE + "jingles_HIT01.ogg", JINGLE),
    "trainer": Cue(K_JINGLE + "jingles_HIT03.ogg", JINGLE),
    "faint": Cue(K_DIGITAL + "lowDown.ogg", HIT),
    "throw": Cue(SWISH + "swish-6.wav", LAYER),
    "capture": Cue(K_JINGLE + "jingles_PIZZI10.ogg", JINGLE),
    "break": Cue(COMBAT + "Break_01_s01.wav", HIT, .5),
    "xp": Cue(RPG + "item_gem_01.ogg", UI, .6),
    "level": Cue(K_JINGLE + "jingles_SAX02.ogg", JINGLE),
    "victory": Cue(K_JINGLE + "jingles_STEEL10.ogg", JINGLE),
    "defeat": Cue(K_JINGLE + "jingles_SAX14.ogg", JINGLE),
    "badge": Cue(K_JINGLE + "jingles_STEEL02.ogg", JINGLE),
    # Layers on a strike: how well it landed, a critical hit, a miss.
    "super": Cue(COMBAT + "Impact_01_s01.wav", HIT, .35),
    "weak": Cue(K_IMPACT + "impactSoft_heavy_001.ogg", HIT, .3),
    "crit": Cue(K_RPG + "drawKnife2.ogg", LAYER, .35),
    "miss": Cue(SWISH + "swish-3.wav", LAYER),
    "quick": Cue(SWISH + "swish-11.wav", LAYER, effects=("pitch", "300")),
    # Techniques and what they leave behind.
    "burn": Cue(FLAME + "flame_0.ogg", LAYER, .6),
    "toxic": Cue(WATER + "bubble_03.ogg", LAYER, .6),
    "sleep": Cue(MAGIC + "magical_4.ogg", LAYER, 1.0),
    "drain": Cue(DRAIN + "qubodup-PowerDrain.ogg", LAYER, .8),
    "recoil": Cue(SFX + "hit_04.ogg", LAYER, .35),
    "blur": Cue(SFX2 + "sfx100v2_air_02.ogg", LAYER, .55),
    "buff": Cue(MAGIC + "magical_3.ogg", LAYER, .9),
    "guard": Cue(ZAP + "shieldhit.wav", LAYER, .8),
    "haste": Cue(K_UI + "maximize_004.ogg", LAYER),
    "focus": Cue(MAGIC + "magical_1_0.ogg", LAYER, .8),
    "cure": Cue(CURE + "Cure6.wav", LAYER, 1.0),
    # Moves, by element and weight (internal/client/movesounds.go maps each move).
    "strike-light": Cue(COMBAT + "SmallImpact_02_s01.wav", HIT, .3, .08),
    "strike": Cue(SFX + "hit_03.ogg", HIT, .4, .1),
    "strike-heavy": Cue(COMBAT + "BlastImpact_01_s01.wav", HIT, .6, .1),
    "slash": Cue(K_RPG + "knifeSlice.ogg", HIT, .35, .1),
    "fire-light": Cue(RPG + "spell_fire_07.ogg", HIT, .4, .1),
    "fire": Cue(RPG + "spell_fire_06.ogg", HIT, .55, .1),
    "fire-heavy": Cue(COMBAT + "Fire_Spell_Impact_4_s06.wav", HIT, .9, .2),
    "water-light": Cue(WATER + "splash_03.ogg", HIT, .4, .1),
    "water": Cue(WATER + "splash_04.ogg", HIT, .55, .1),
    "water-heavy": Cue(COMBAT + "Water_Spell_Impact_4_s06.wav", HIT, .9, .2),
    "grass-light": Cue(RPG + "blade_02.ogg", HIT, .35, .1),
    "grass": Cue(COMBAT + "Plant_Spell_Impact_5_s07.wav", HIT, .55, .1),
    "grass-heavy": Cue(COMBAT + "Plant_Spell_Impact_4_s07.wav", HIT, .9, .2),
    "zap-light": Cue(COMBAT + "ElectroZap_s01.wav", HIT, .4, .1),
    "zap": Cue(COMBAT + "HeavyZap_s01.wav", HIT, .55, .1),
    "zap-heavy": Cue(COMBAT + "Lightning_Spell_Impact_4_s06.wav", HIT, .9, .2),
    "wind-light": Cue(SFX2 + "sfx100v2_air_03.ogg", HIT, .35, .1),
    "wind": Cue(COMBAT + "Wind_Spell_Impact_5_s07.wav", HIT, .55, .1),
    "wind-heavy": Cue(COMBAT + "Wind_Spell_Impact_2_s07.wav", HIT, .9, .2),
    "ice-light": Cue(ICE + "LedasLuzta2.ogg", HIT, .4, .1),
    "ice": Cue(COMBAT + "Ice_Spell_Impact_5_s06.wav", HIT, .55, .1),
    "ice-heavy": Cue(COMBAT + "Ice_Spell_Impact_4_s06.wav", HIT, .9, .2),
    "poison-light": Cue(WATER + "slime_12.ogg", HIT, .35, .1),
    "poison": Cue(WATER + "slime_15.ogg", HIT, .5, .1),
    "poison-heavy": Cue(RPG + "creature_slime_02.ogg", HIT, .8, .1),
}


def frames(seconds):
    return max(1, round(seconds * RATE))


def tool(name):
    path = shutil.which(name)
    if not path:
        sys.exit(f"sounds.py: {name} is required to build the sound effects (install {name})")
    return path


def decode(cue):
    """cue's source as mono float samples at RATE, through SoX."""
    raw = subprocess.run([tool("sox"), "-D", str(UPSTREAM / cue.source), "-t", "f32", "-e", "floating-point",
                          "-c", "1", "-", "rate", "-v", str(RATE), *cue.effects], check=True, capture_output=True).stdout
    samples = array.array("f")
    samples.frombytes(raw)
    if sys.byteorder == "big":
        samples.byteswap()
    return samples.tolist()


def windows(samples, win):
    """The RMS of each win-long window, stepping by a third of win."""
    step = max(1, win // 3)
    return [(i, math.sqrt(sum(v * v for v in samples[i:i + win]) / win))
            for i in range(0, max(1, len(samples) - win), step)]


def trim(cue, samples):
    floor = FLOOR * max(abs(v) for v in samples)
    loud = [i for i, v in enumerate(samples) if abs(v) > floor]
    start, end = loud[0], loud[-1] + 1
    if cue.onset is not None:
        loudest = max(windows(samples, frames(.03)), key=lambda w: w[1])[0]
        start = max(start, loudest - frames(cue.onset))
    out = samples[start:end]
    if cue.length is not None and len(out) > frames(cue.length):
        out = out[:frames(cue.length)]
        fade = frames(min(.15, cue.length / 3))
        for i in range(fade):
            out[-1 - i] *= (i / fade) ** 2
    return out


def normalize(cue, samples):
    loudest = max(r for _, r in windows(samples, frames(.03)))
    gain = min(cue.level / loudest, PEAK / max(abs(v) for v in samples))
    out = [v * gain for v in samples]
    fade = min(len(out) // 2, frames(.004))
    for i in range(fade):  # no click at either end
        out[i] *= i / fade
        out[-1 - i] *= i / fade
    return out


def encode(path, samples):
    """samples as a mono MP3. LAME's VBR keeps short effects small; its header records the
    encoder delay, and the browser skips any leading silence when it plays the cue."""
    pcm = array.array("h", (round(max(-1, min(1, v)) * 32767) for v in samples))
    if sys.byteorder == "big":
        pcm.byteswap()
    subprocess.run([tool("lame"), "--quiet", "-r", "-s", str(RATE / 1000), "--bitwidth", "16", "--signed",
                    "--little-endian", "-m", "m", "-V", "4", "--noreplaygain", "-", str(path)],
                   input=pcm.tobytes(), check=True)


def build(root):
    for name, cue in CUES.items():
        encode(Path(root) / (name + ".mp3"), normalize(cue, trim(cue, decode(cue))))


if __name__ == "__main__":
    out = Path(sys.argv[1])
    out.mkdir(parents=True, exist_ok=True)
    build(out)
