"""Check sound effects and the volume setting in the real client.

Runs the real server on a temporary database and drives the compiled WASM client in Chromium
at a 390x844 phone with touch and a 1280x800 desktop with the mouse. Reads the cues asked for
and started through window.lowtideSound(), so nothing is listened to. Checks that nothing
loads or sounds before the first gesture, which fetches only the common cues, and that a
battle fetches its moves' sounds as it starts; that menus, Back and a disabled button sound
select, back and error; that a wild and a trainer encounter, each move's own sound with its
super-effective or not-very-effective layer (in a wild battle and in a duel, heard alike by
both riders), a faint, a capture's throw and outcome, victory with a level-up, defeat, a
purchase, the clinic's heal, a gym badge and a door each sound their own cue once; that at
most three cues sound at once and a jingle outlasts menu ticks; that the Settings volume
persists across a reload; and that the header's mute keeps it. Prints how long cues took
from the request to starting.

Every page runs under an iOS Safari-like policy injected before the client loads: an
AudioContext made outside a gesture stays suspended, and resume() works only synchronously
inside touchend, a touch's pointerup, click, keydown or a mouse press, never from a promise or
a fetch. An analyser on the output checks that cues are really audible, not just started.
Also checks that the page asks iOS for media playback (navigator.audioSession, so the
Ring/Silent switch doesn't mute it) only while sound is on, and that a context Safari
interrupted in the background resumes on returning to the page without another tap.

Usage: python3 tools/sound_smoke.py   (run from the repository root after `make`)
"""
import json
import sys
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import sync_playwright

import browser_smoke as smoke
import pvp_smoke
from browser_smoke import Game, center, free_addr, seed_save, start, stop, wait

SHOTS = Path.home() / ".copilot/session-state/37dd089f-1799-4d31-986b-6362b0780a54/files/sfx"
ACT_ATTACK = 4
SMOG, SKIM, BURR = 0, 1, 2
OUTCOMES = {"victory", "level", "defeat", "badge", "capture", "break"}
# The cues the client fetches once unlocked (internal/client/sound.go's commonCues), and
# the sounds of the moves these battles use (internal/client/movesounds.go), by Move.
COMMON = {"select", "back", "error", "door", "money", "heal", "encounter", "trainer", "faint", "throw", "capture",
          "break", "xp", "level", "victory", "defeat", "badge", "super", "weak", "crit", "miss", "quick", "burn",
          "toxic", "sleep", "drain", "recoil", "blur", "buff", "guard", "haste", "focus", "cure"}
MOVE_CUES = {1: "strike-light", 3: "fire-light", 5: "water-light", 7: "grass-light"}
LATENCY, OUTPUT = [], [0, 0]
# Injected before the client: the iOS-like gesture policy, a stand-in navigator.audioSession
# and an analyser tapping every connection to the speakers, reported in window.audioProbe.
PROBE = """(() => {
  const probe = window.audioProbe = { peak: 0, denied: 0 };
  if (!navigator.audioSession) navigator.audioSession = { type: "auto" };
  const Native = window.AudioContext;
  let gesture = false;
  for (const event of ["touchend", "click", "keydown", "mousedown", "pointerup"]) {
    window.addEventListener(event, (e) => {
      if (event !== "pointerup" || e.pointerType !== "mouse") gesture = true;
      setTimeout(() => { gesture = false; });
    }, { capture: true });
  }
  const resume = Native.prototype.resume, suspend = Native.prototype.suspend;
  const started = new WeakSet(); // contexts a gesture has started, which may resume later
  Native.prototype.resume = function () {
    if (!started.has(this)) {
      if (!gesture) { probe.denied++; return new Promise(() => {}); } // WebKit waits for a gesture
      started.add(this);
    }
    return resume.call(this);
  };
  // Safari interrupts audio in the background; this stands in for it.
  probe.interrupt = () => { suspend.call(probe.context); probe.peak = 0; };
  window.AudioContext = function (...args) {
    const context = probe.context = new Native(...args);
    if (gesture) started.add(context); else suspend.call(context);
    return context;
  };
  window.AudioContext.prototype = Native.prototype;
  const connect = AudioNode.prototype.connect;
  AudioNode.prototype.connect = function (to, ...rest) {
    const node = connect.call(this, to, ...rest);
    if (to instanceof AudioDestinationNode) {
      const analyser = probe.analyser ||= this.context.createAnalyser();
      connect.call(this, analyser);
      const samples = new Float32Array(analyser.fftSize);
      probe.timer ||= setInterval(() => {
        // A suspended analyser keeps returning its last frame, which is not new output.
        if (analyser.context.state !== "running") return;
        analyser.getFloatTimeDomainData(samples);
        for (const v of samples) probe.peak = Math.max(probe.peak, Math.abs(v));
      }, 5);
    }
    return node;
  };
})()"""


def sound(g):
    return json.loads(g.page.evaluate("lowtideSound()"))


def audio(g):
    return sound(g)["Audio"]


def played(g, since):
    return audio(g)["Played"][since:]


def mark(g):
    return len(audio(g)["Played"])


def strike_cues(beat):
    """The move's sound, then the miss, effectiveness or critical layer the beat calls for."""
    cue = MOVE_CUES.get(beat.get("Move", 0), "strike")
    return [cue] + (["miss"] if beat.get("Miss") else ["crit"] if beat.get("Crit") else [])


def close(g):
    a = audio(g)
    LATENCY.extend(a["Latency"])
    OUTPUT[:] = [a["BaseLatency"], a["OutputLatency"]]
    assert not g.errors, g.errors
    g.page.context.close()


def heard(g, since, cues, name, timeout=10):
    """Wait until every cue in cues has played since the mark, and return what played."""
    wait(g.page, lambda: set(cues) <= set(played(g, since)), f"{name}: {cues} after {played(g, since)}", timeout)
    return played(g, since)


def once(got, cues, name):
    for cue in cues:
        assert got.count(cue) == 1, f"{name}: {cue} must sound once, got {got}"


def save(pos, party=None, battle=None, **extra):
    ally = {"ID": 1, "Species": SMOG, "Level": 5, "XP": 125, "HP": 48, "PP": [25, 16, 0, 0]}
    s = {"Party": party or [ally], "NextID": 3, "Bag": [5, 0, 3], "Money": 140,
         "Pos": {"Map": pos[0], "X": pos[1], "Y": pos[2]}, "Dir": 3, "Turn": 1} | extra
    if battle:
        s["Battle"] = battle
    return s


def wild(*foes, title="Wild Pogo"):
    return {"Wild": True, "Title": title, "Foes": list(foes), "Log": [title.split(" ", 1)[1] + " appeared!"]}


def foe(species, hp=1, level=3):
    return {"ID": 0, "Species": species, "Level": level, "HP": hp, "PP": [25, 20, 0, 0]}


def open_game(browser, url, db, state, mobile=True):
    g = Game(browser, mobile=mobile)
    g.page.add_init_script(PROBE)
    seed_save(g, url, db, state)
    g.launch(url, signed_in=True)
    return g


def unlock(g):
    """Nothing sounds or loads before a gesture; a tap on the empty map unlocks audio."""
    g.page.wait_for_timeout(800)
    s = sound(g)
    assert not s["Unlocked"] and not s["Requested"] and s["Audio"]["State"] == "none", s
    assert not s["Audio"]["Played"] and not s["Audio"]["Sounding"] and not s["Audio"]["Loaded"], s
    assert not g.page.evaluate(
        "performance.getEntriesByType('resource').some(e => e.name.endsWith('.mp3'))"), "a sound loaded before a gesture"
    view = g.report()["view"]
    g.tap(view["Min"]["X"] + 30, view["Min"]["Y"] + 30)
    wait(g.page, lambda: sound(g)["Unlocked"] and audio(g)["State"] == "running", "the first gesture unlocks audio")
    wait(g.page, lambda: COMMON <= set(audio(g)["Loaded"]), "the common cues load after the gesture")


def peak(g):
    return g.page.evaluate("audioProbe.peak")


def audible(g):
    """The context runs under the iOS-like policy, asks for media playback, and a cue is heard."""
    assert g.page.evaluate("navigator.audioSession.type") == "playback"
    assert peak(g) < 0.001, f"silence before any cue: {peak(g)}"
    since = mark(g)
    r = g.report()
    press(g, r["settings"])
    heard(g, since, ["select"], "the gear")
    wait(g.page, lambda: peak(g) > 0.02, "the select cue reaches the speakers")
    press(g, r["back"])
    wait(g.page, lambda: not audio(g)["Sounding"], "the cues finish")


def foreground(g):
    """A context interrupted in the background drops cues rather than holding them, and
    returning to the page resumes it without another tap."""
    g.page.evaluate("audioProbe.interrupt()")
    wait(g.page, lambda: audio(g)["State"] == "suspended", "the interruption suspends audio")
    g.page.evaluate("audioProbe.peak = 0")  # forget any tail heard before the suspension landed
    g.page.wait_for_timeout(1600)  # beyond the grace a gesture's resume gets
    since = mark(g)
    g.page.evaluate("window.lowtideAudio.play('select', false)")
    g.page.wait_for_timeout(300)
    assert played(g, since) == [] and peak(g) < 0.001, f"an interrupted context held {played(g, since)}"
    g.page.evaluate("document.dispatchEvent(new Event('visibilitychange'))")
    wait(g.page, lambda: audio(g)["State"] == "running", "returning to the page resumes audio")
    assert peak(g) < 0.001, "nothing held plays on resuming"
    since = mark(g)
    g.page.evaluate("window.lowtideAudio.play('select', false)")
    heard(g, since, ["select"], "a cue after resuming")
    wait(g.page, lambda: peak(g) > 0.02, "a cue after resuming reaches the speakers")
    wait(g.page, lambda: not audio(g)["Sounding"], "the cue finishes")


def press(g, r):
    g.tap(*center(r))


def attack(g, slot=0, timeout=30):
    """Choose a move once the battle menu takes it, and return the server's result."""
    since, sent = len(g.incoming), len(g.outgoing)
    g.read_until(lambda: True, "battle menu", timeout=timeout)
    cell = g.report()["moves"][slot]
    for _ in range(100):
        press(g, cell)
        g.page.wait_for_timeout(120)
        if any(i[0] == ACT_ATTACK for i in g.outgoing[sent:]):
            break
    else:
        raise AssertionError("no attack was sent")
    return g.message(lambda m: (m.get("Result") or {}).get("Beats"), "attack resolved", since=since)


def settings(g, mobile):
    """Menus sound select and back; the Sound row steps the volume, which a reload keeps;
    the header's speaker mutes and unmutes without losing the step."""
    r = g.report()
    since = mark(g)
    press(g, r["settings"])
    heard(g, since, ["select"], "the gear")
    assert sound(g)["Volume"] == 75 and not sound(g)["Muted"], sound(g)
    since = mark(g)
    press(g, r["settingsRows"]["Sound"])
    wait(g.page, lambda: sound(g)["Volume"] == 100, "the Sound row steps 75% to 100%")
    heard(g, since, ["select"], "the volume preview")
    assert g.page.evaluate("localStorage.getItem('lowtide-volume')") == "100"
    press(g, r["settingsRows"]["Sound"])
    wait(g.page, lambda: sound(g)["Volume"] == 0, "100% steps to Off")
    since = mark(g)
    press(g, r["settingsRows"]["Sound"])
    wait(g.page, lambda: sound(g)["Volume"] == 25, "Off steps to 25%")
    heard(g, since, ["select"], "25% previews")
    press(g, r["settingsRows"]["Sound"])
    wait(g.page, lambda: sound(g)["Volume"] == 50, "25% steps to 50%")
    g.page.wait_for_timeout(300)
    name = "settings-volume-" + ("mobile" if mobile else "desktop")
    g.shot(name)
    if SHOTS.parent.exists():
        SHOTS.mkdir(exist_ok=True)
        g.page.screenshot(path=str(SHOTS / f"{name}.png"))
    since = mark(g)
    press(g, r["back"])
    once(heard(g, since, ["back"], "Back"), ["back"], "Back")
    assert "select" not in played(g, since), played(g, since)

    # Muting keeps the step; nothing sounds while muted, and unmuting brings it back.
    since = mark(g)
    press(g, r["sound"])
    wait(g.page, lambda: sound(g)["Muted"], "the speaker mutes")
    assert sound(g)["Volume"] == 50 and not audio(g)["Sounding"], sound(g)
    assert g.page.evaluate("navigator.audioSession.type") == "auto", "muted, the page leaves iOS's audio session alone"
    assert g.page.evaluate("[localStorage.getItem('lowtide-sound'), localStorage.getItem('lowtide-volume')]") == ["off", "50"]
    press(g, r["settings"])
    g.page.wait_for_timeout(400)
    assert played(g, since) == [], f"muted, yet {played(g, since)}"
    press(g, r["back"])
    g.page.reload()
    g.page.locator("canvas").wait_for(timeout=20_000)
    g.page.wait_for_timeout(800)
    s = sound(g)
    assert s["Muted"] and s["Volume"] == 50 and not s["Audio"]["Played"], f"a reload keeps mute and volume: {s}"
    press(g, r["sound"])
    wait(g.page, lambda: not sound(g)["Muted"], "the speaker unmutes")
    assert sound(g)["Volume"] == 50
    heard(g, 0, ["select"], "unmuting previews")
    assert g.page.evaluate("navigator.audioSession.type") == "playback"
    wait(g.page, lambda: peak(g) > 0.01, "unmuting is audible")
    g.page.reload()
    g.page.locator("canvas").wait_for(timeout=20_000)
    wait(g.page, lambda: g.page.evaluate("!!window.lowtideSound"), "client after reload")
    s = sound(g)
    assert not s["Muted"] and s["Volume"] == 50, f"a reload keeps the volume: {s}"


def voices(g):
    """At most three cues sound at once: the oldest menu tick makes room, a jingle outlasts
    them, and a new jingle replaces the old one rather than sounding over it."""
    play = "([n, j]) => window.lowtideAudio.play(n, j)"
    g.page.evaluate(play, ["victory", True])
    for name in ("select", "back", "error"):
        g.page.evaluate(play, [name, False])
    sounding = audio(g)["Sounding"]
    assert sounding == ["victory", "back", "error"], sounding
    g.page.evaluate(play, ["badge", True])
    sounding = audio(g)["Sounding"]
    assert "victory" not in sounding and sounding[-1] == "badge" and len(sounding) <= 3, sounding
    wait(g.page, lambda: not audio(g)["Sounding"], "the cues finish")


def menus(browser, url, db, mobile):
    g = open_game(browser, url, db, save((0, 7, 10)), mobile)
    unlock(g)
    assert not set(audio(g)["Loaded"]) - COMMON, f"move sounds load only for a battle: {audio(g)['Loaded']}"
    audible(g)
    if mobile:
        voices(g)
        foreground(g)
    settings(g, mobile)
    close(g)


def shop(browser, url, db, mobile):
    """A full stack's disabled Buy sounds an error and nothing else; a purchase only money."""
    g = open_game(browser, url, db, save((29, 4, 3), Bag=[99, 0, 3]), mobile)
    unlock(g)
    since = len(g.incoming)
    g.interact() if mobile else g.page.keyboard.press("e")
    g.message(lambda m: (m.get("Result") or {}).get("Panel") == "shop", "shop opened", since=since)
    g.page.wait_for_timeout(400)
    buy = g.report()["shopBuy"]
    since, sent = mark(g), len(g.outgoing)
    press(g, buy[0])
    once(heard(g, since, ["error"], "a disabled Buy"), ["error"], "a disabled Buy")
    g.page.wait_for_timeout(300)
    assert played(g, since) == ["error"] and len(g.outgoing) == sent, played(g, since)
    since, at = mark(g), len(g.incoming)
    press(g, buy[1])
    g.player(lambda p: p["Bag"][1] == 1, since=at)
    got = heard(g, since, ["money"], "a purchase")
    g.page.wait_for_timeout(400)
    assert played(g, since) == ["money"], f"a purchase sounds only money: {played(g, since)}"
    close(g)


def clinic(browser, url, db):
    party = [{"ID": 1, "Species": SMOG, "Level": 5, "XP": 125, "HP": 9, "PP": [25, 16, 0, 0]}]
    g = open_game(browser, url, db, save((30, 6, 3), party))
    unlock(g)
    since, at = mark(g), len(g.incoming)
    g.interact()
    g.message(lambda m: "fully restored" in ((m.get("Result") or {}).get("Text") or ""), "the nurse heals", since=at)
    heard(g, since, ["heal"], "the nurse")
    g.page.wait_for_timeout(500)
    assert played(g, since) == ["heal"], f"the nurse sounds only heal: {played(g, since)}"
    close(g)


def door(browser, url, db):
    g = open_game(browser, url, db, save((0, 14, 10)))
    unlock(g)
    since, at = mark(g), len(g.incoming)
    g.tap(*g.pad("up"))
    g.message(lambda m: (m.get("Pos") or {}).get("Map") == 29, "into the shop", since=at)
    g.page.wait_for_timeout(800)
    got = played(g, since)
    assert got == ["door"], f"walking in sounds the door once: {got}"
    close(g)


def encounter(browser, url, db):
    g = open_game(browser, url, db, save((1, 21, 4)))
    unlock(g)
    since, at = mark(g), len(g.incoming)
    for i in range(80):
        if any((m.get("Player") or {}).get("Battle") for m in g.incoming[at:]):
            break
        g.tap(*g.pad("right" if i % 2 == 0 else "left"))
        g.page.wait_for_timeout(155)
    assert g.message(lambda m: (m.get("Player") or {}).get("Battle"), "wild encounter", since=at)["Player"]["Battle"]["Wild"]
    got = heard(g, since, ["encounter"], "a wild encounter")
    once(got, ["encounter"], "a wild encounter")
    assert "trainer" not in got, got
    close(g)


def trainer(browser, url, db):
    g = open_game(browser, url, db, save((1, 17, 10)))
    g.can_interact()
    unlock(g)
    g.challenge()
    since = mark(g)
    got = heard(g, since, ["trainer"], "a trainer encounter")
    once(got, ["trainer"], "a trainer encounter")
    assert "encounter" not in got, got
    close(g)


def battle(browser, url, db, species, slot, hit, mobile=True, name="battle"):
    """Attack a foe on 1 HP: each strike sounds its move and the hit its layer, unless it
    missed, and the win sounds once. The battle's move sounds load as it starts."""
    g = open_game(browser, url, db, save((1, 17, 10), battle=wild(foe(species))), mobile)
    unlock(g)
    moves = {MOVE_CUES[1], MOVE_CUES[3], MOVE_CUES[{SKIM: 5, BURR: 7}[species]]}
    wait(g.page, lambda: moves <= set(audio(g)["Loaded"]), f"{name}: the battle's move sounds load")
    since = mark(g)
    res = attack(g, slot)["Result"]
    strikes = [b for b in res["Beats"] if b["Kind"] == 1]
    assert all(b.get("Move") for b in strikes), strikes
    mine = strike_cues(strikes[-1] if strikes[-1]["Side"] == 1 else strikes[0])
    if hit and "miss" not in mine:
        mine.append(hit)
    expect = [c for b in strikes for c in strike_cues(b)] + mine[1:]
    if res.get("Sound") in ("level", "victory"):
        expect += ["faint", "xp", "victory"] + (["level"] if res["Sound"] == "level" else [])
    heard(g, since, expect, name, timeout=30)
    g.read_on(f"{name} messages")
    got = played(g, since)
    for b in strikes:
        assert strike_cues(b)[0] in got, f"{name}: {b} sounds its move: {got}"
    for cue in mine[1:]:
        assert cue in got, f"{name}: expected {mine}, got {got}"
    assert not (set(got) & OUTCOMES) - set(expect), f"{name}: extra outcome cue in {got}"
    close(g)
    return mine


def duel(browser, url, db):
    """A duel sounds each move for both riders as a wild battle does: Ana's Smog uses Sparks
    on Ryan's Burr, a super-effective Fire move, and Burr answers with Bump; both riders
    hear both moves and the super-effective layer."""
    a, b = Game(browser), Game(browser)
    # Both survive the turn, so each rider picks a move.
    smog = pvp_smoke.monster(1, SMOG, 20, 108) | {"Learned": [3, 0, 0, 0]}
    pvp_smoke.seed(a, url, db, "Ana", {"Map": 0, "X": 6, "Y": 12}, [smog])
    b_id = pvp_smoke.seed(b, url, db, "Ryan", {"Map": 0, "X": 7, "Y": 12}, [pvp_smoke.monster(1, BURR, 30, 151)])
    a.launch(url, signed_in=True)
    b.launch(url, signed_in=True)
    for g in (a, b):
        unlock(g)
    pvp_smoke.challenge(a, b, b_id)
    for g in (a, b):
        wait(g.page, lambda: {"fire-light", "strike-light"} <= set(audio(g)["Loaded"]), "the duel's move sounds load")
    since = [mark(a), mark(b)]
    at = [len(a.incoming), len(b.incoming)]
    pvp_smoke.attack(a)
    pvp_smoke.attack(b)
    heard_by = []
    for g, s, i in zip((a, b), since, at):
        beats = g.message(lambda m: any(x["Kind"] == 1 for x in (m.get("Result") or {}).get("Beats", [])),
                          "duel turn", since=i)["Result"]["Beats"]
        strikes = [x for x in beats if x["Kind"] == 1]
        sparks = next(x for x in strikes if x.get("Move") == 3)
        expect = [c for x in strikes for c in strike_cues(x)] + ([] if sparks.get("Miss") else ["super"])
        heard_by.append(heard(g, s, expect, "duel strikes", timeout=30))
    for g in (a, b):
        close(g)
    return heard_by


def capture(browser, url, db):
    g = open_game(browser, url, db, save((1, 17, 10), battle=wild(foe(9))))
    g.can_attack()
    unlock(g)
    g.tap(*smoke.center(g.report()["tabs"]["Bag"]))
    smoke.button_color(g, g.report()["moves"][0], smoke.GOLD, "snare button")
    since, at = mark(g), len(g.incoming)
    g.bump()
    res = g.message(lambda m: any(b["Kind"] == 5 for b in (m.get("Result") or {}).get("Beats", [])), "capture")
    caught = next(b for b in res["Result"]["Beats"] if b["Kind"] == 5)["Value"] > 0
    outcome = "capture" if caught else "break"
    got = heard(g, since, ["throw", outcome], "a capture", timeout=15)
    g.read_on("capture messages")
    got = played(g, since)
    once(got, ["throw", outcome], "a capture")
    assert ("break" if caught else "capture") not in got and "victory" not in got, got
    close(g)
    return outcome


def defeat(browser, url, db):
    party = [{"ID": 1, "Species": SMOG, "Level": 5, "XP": 0, "HP": 1, "PP": [25, 16, 0, 0]}]
    strong = foe(9, hp=227, level=50) | {"PP": [25, 0, 0, 0]}
    state = save((1, 17, 10), party, wild(strong), Respawn={"Map": 2, "X": 4, "Y": 9}, RespawnDir=3)
    g = open_game(browser, url, db, state)
    unlock(g)
    since = mark(g)
    attack(g)
    got = heard(g, since, ["defeat"], "a defeat", timeout=30)
    g.read_on("defeat messages")
    got = played(g, since)
    once(got, ["defeat", "faint"], "a defeat")
    assert not {"victory", "level", "badge"} & set(got), got
    close(g)


def badge(browser, url, db):
    """Winning a gym's last battle sounds the badge fanfare in place of the victory jingle."""
    gym = {"Wild": False, "Title": "Captain Rio", "Trainer": 1, "Badge": 1, "Prize": 200,
           "Foes": [foe(BURR)], "Log": ["Captain Rio sent out Burr."]}
    g = open_game(browser, url, db, save((7, 8, 5), battle=gym))
    unlock(g)
    since = mark(g)
    res = attack(g)
    assert res["Result"]["Sound"] == "badge" and res["Player"]["Badges"][0], res["Result"]
    got = heard(g, since, ["badge"], "a badge", timeout=30)
    g.read_on("badge messages")
    got = played(g, since)
    once(got, ["badge", "faint"], "a badge")
    assert "victory" not in got, got
    close(g)


def main():
    Path("build").mkdir(exist_ok=True)
    smoke.DISCORD = smoke.FakeDiscord()
    with TemporaryDirectory(dir="build") as tmp, sync_playwright() as pw:
        db = Path(tmp) / "game.db"
        child, url = start(db, free_addr())
        try:
            browser = pw.chromium.launch()
            for mobile in (True, False):
                menus(browser, url, db, mobile)
                shop(browser, url, db, mobile)
            clinic(browser, url, db)
            door(browser, url, db)
            encounter(browser, url, db)
            trainer(browser, url, db)
            hits = [battle(browser, url, db, SKIM, 0, None, name="plain hit"),
                    battle(browser, url, db, BURR, 1, "super", name="super-effective hit"),
                    battle(browser, url, db, SKIM, 1, "weak", mobile=False, name="not-very-effective hit")]
            duelled = duel(browser, url, db)
            caught = capture(browser, url, db)
            defeat(browser, url, db)
            badge(browser, url, db)
        finally:
            stop(child)
    LATENCY.sort()
    print(f"Passed: under an iOS-like gesture policy, nothing loads or sounds before a gesture and cues are audible "
          "after it; media playback is asked for only while sound is on; an interrupted context resumes on returning; "
          f"common cues load then, move sounds as a battle starts; "
          f"select, back and error menus; at most three voices with jingle priority; wild and trainer encounters; "
          f"hits {hits}; duel heard alike {duelled}; capture ({caught}); defeat; money, heal, badge and door each "
          "once; volume steps persist across a reload and mute keeps them, at 390x844 and 1280x800.")
    if LATENCY:
        print(f"Cue request to start: median {LATENCY[len(LATENCY) // 2]} ms, max {LATENCY[-1]} ms over {len(LATENCY)} cues; "
              f"the browser adds {OUTPUT[0] * 1000:.1f} ms base and {OUTPUT[1] * 1000:.1f} ms output latency.")


if __name__ == "__main__":
    sys.exit(main())
