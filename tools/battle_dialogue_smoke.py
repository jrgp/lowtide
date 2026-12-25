"""Check battle message pacing in the real client.

Routine messages (moves, damage, faints, XP before a battle ends) read on by themselves at
a reading pace; outcomes (captures, the consolidated victory summary, waking up after a
defeat) wait for Continue. Covers keyboard, mouse and touch, held keys and touches, rapid
taps, the input that picks an action, a run that returns to the map with no input, the win,
capture and loss endings, the Auto battle text setting and a duel where one rider never
reads. Run from the repository root after `make`.
"""
import json
import sqlite3
import time
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import sync_playwright

import browser_smoke as smoke
import pvp_smoke
from browser_smoke import GOLD, Game, center, free_addr, start, stop, wait

SHOTS = Path.home() / ".copilot/session-state/37dd089f-1799-4d31-986b-6362b0780a54/files/battle-dialogue"
ACT_ATTACK, ACT_FLEE = 4, 7


def shot(g, name):
    """Save a screenshot to build/ and, when the session folder exists, beside the report."""
    g.shot(f"battle-dialogue-{name}")
    if SHOTS.parent.exists():
        SHOTS.mkdir(exist_ok=True)
        g.page.screenshot(path=str(SHOTS / f"{name}.png"))


def waiting(g, name, timeout=10, armed=True, manual=None):
    """Wait for a fully typed message that, if armed, accepts input and, if manual is set,
    does or doesn't wait for Continue."""
    ok = lambda d: d["Waiting"] and (d["Armed"] or not armed) and (manual is None or d["Manual"] == manual)
    return wait(g.page, lambda: (lambda d: d if ok(d) else None)(g.dialogue()), name, timeout)


def stays(g, d, seconds, name):
    """The message d is still on screen, unread, after the given time."""
    g.page.wait_for_timeout(int(seconds * 1000))
    now = g.dialogue()
    assert now["Read"] == d["Read"] and now["Text"] == d["Text"] and now["Waiting"], f"{name}: {d} became {now}"


def read_one(g, how, name):
    """Read on with one input and check exactly one message was read."""
    d = waiting(g, name)
    how()
    wait(g.page, lambda: g.dialogue()["Read"] > d["Read"], f"{name} reads on")
    g.page.wait_for_timeout(250)
    assert g.dialogue()["Read"] == d["Read"] + 1, f"{name} read more than one message"


def attack(g):
    """Pick the first move, the way a player does once the battle menu is back."""
    since = len(g.outgoing)
    g.can_attack()
    g.bump()
    wait(g.page, lambda: any(i[0] == ACT_ATTACK for i in g.outgoing[since:]), "attack sent")


def watch(g, until, timeout=30):
    """With no input, record each message shown until until(d) holds: [text, manual, seconds shown]."""
    seen, end = [], time.monotonic() + timeout
    while True:
        d = g.dialogue()
        if until(d):
            break
        assert time.monotonic() < end, f"timed out with no input after {seen}"
        if d["Waiting"] and (not seen or seen[-1][3] != d["Read"]):
            seen.append([d["Text"], d["Manual"], time.monotonic(), d["Read"]])
        g.page.wait_for_timeout(30)
    now = time.monotonic()
    return [[t, m, (seen[i + 1][2] if i + 1 < len(seen) else now) - at] for i, (t, m, at, _) in enumerate(seen)]


def overworld(g, name):
    if g.mobile:
        g.can_talk()
    else:
        t = g.report()["compact"]["talk"]["Min"]
        g.color(t["X"] + 4, t["Y"] + 4, GOLD, f"{name}: desktop overworld controls")


def ends_after_ack(g, last, name):
    """Routine messages read on by themselves up to the outcome, which waits until acknowledged."""
    shown = watch(g, lambda d: d["Waiting"] and d["Armed"] and d["Text"].startswith(last))
    assert all(not m for _, m, _ in shown), f"{name}: only the outcome waits for Continue: {shown}"
    d = waiting(g, f"{name} outcome", manual=True)
    stays(g, d, 1.5, f"{name} outcome waits")
    assert g.dialogue()["Steps"] > 0, f"{name}: the battle closed before the outcome was read"
    if g.mobile:
        assert g.pixel(115, g.h - 95) != GOLD, f"{name}: the overworld came back before the outcome was read"
    g.press_continue()
    g.read_on(f"{name} after the outcome")
    overworld(g, name)
    return d


def portrait_touch(browser, url, db):
    """Touch: routine messages read on alone, a burst of taps reads one, a held touch doesn't
    read the outcome, and a tap on the panel does."""
    g = Game(browser)
    smoke.seed(g, url, db, "victory")
    g.launch(url, signed_in=True)
    attack(g)
    first = waiting(g, "first message after the attack", manual=False)
    wait(g.page, lambda: g.dialogue()["Read"] > first["Read"], "a routine message reads on with no input", 6)
    gone = time.monotonic()

    # A rapid burst on a routine message reads exactly one message.
    d = waiting(g, "second message")
    assert time.monotonic() - gone < 6
    for _ in range(4):
        g.tap(*center(g.report()["continue"]))
    wait(g.page, lambda: g.dialogue()["Read"] > d["Read"], "a burst of taps reads on")
    g.page.wait_for_timeout(400)
    assert g.dialogue()["Read"] == d["Read"] + 1, ("burst", d, g.dialogue())

    # A touch held while the outcome arrives doesn't read it, even when lifted.
    c = center(g.report()["continue"])
    g.down(*c, 3)
    d = waiting(g, "outcome under a held touch", armed=False, manual=True, timeout=15)
    assert d["Text"].startswith("Victory!"), d
    shot(g, "waiting-for-continue")
    stays(g, d, 0.6, "a held touch")
    g.up(3)
    stays(g, d, 1.5, "lifting a touch that started earlier")
    box = g.report()["dialogue"]
    g.tap(box["Min"]["X"] + 20, box["Min"]["Y"] + 20)
    wait(g.page, lambda: g.dialogue()["Steps"] == 0, "a tap on the dialogue panel reads the outcome")
    g.can_talk()
    assert not g.errors, g.errors
    g.page.context.close()


def reward_summary(browser, url, db):
    """The victory's money, XP and level-up are one panel that waits; save its screenshot."""
    g = Game(browser)
    smoke.seed(g, url, db, "victory")
    g.launch(url, signed_in=True)
    attack(g)
    shown = watch(g, lambda d: d["Waiting"] and d["Armed"] and d["Text"].startswith("Victory!"))
    assert shown and all(not m for _, m, _ in shown), shown
    assert min(s for _, _, s in shown) >= 0.8, f"each routine message stays at least 0.8 s: {shown}"
    d = waiting(g, "victory summary", manual=True)
    assert d["Text"].startswith("Victory! +$17. ") and " gained " in d["Text"] and "reached level 6!" in d["Text"], d
    shot(g, "reward-summary")
    stays(g, d, 1.0, "the summary waits")
    g.press_continue()
    g.can_talk()
    g.page.context.close()


def endings(browser, url, db):
    """A run returns to the map with no input; capture and defeat wait for their outcome."""
    g = Game(browser)
    smoke.seed(g, url, db, "victory")
    g.launch(url, signed_in=True)
    g.can_attack()
    since = len(g.outgoing)
    g.tap(*center(g.report()["tabs"]["Swap"]))  # Moves -> Swap shows the same tabs row
    g.tap(*center(g.report()["tabs"]["Move"]))
    run = run_tab(g)
    g.tap(*run)
    wait(g.page, lambda: any(i[0] == ACT_FLEE for i in g.outgoing[since:]), "run sent")
    sent = len(g.outgoing)
    wait(g.page, lambda: g.dialogue()["Steps"] > 0, "the escape is shown")
    shown = watch(g, lambda d: d["Steps"] == 0, timeout=8)
    assert [t for t, _, _ in shown] == ["Got away safely!"] and not shown[0][1], shown
    assert shown[0][2] >= 0.8, f"the escape shows long enough to read: {shown}"
    assert len(g.outgoing) == sent, "the run needed no input to end"
    g.can_talk()
    g.page.context.close()

    g = Game(browser)
    smoke.seed(g, url, db, "capture")
    g.launch(url, signed_in=True)
    g.can_attack()
    g.tap(89, g.h - 16)  # Bag
    g.color(15, g.h - 102, GOLD, "snare button")
    since = len(g.incoming)
    g.tap(56, g.h - 89)
    res = g.message(lambda m: any(b["Kind"] == 5 for b in m.get("Result", {}).get("Beats", [])), "capture", since=since)
    caught = res["Result"]["Beats"][0]["Value"] > 0
    d = waiting(g, "capture result", manual=True)
    assert d["Text"].startswith("You threw a Snare."), d
    stays(g, d, 1.2, "the capture result waits")
    if caught:
        g.press_continue()
        g.read_on("capture outcome")
        g.can_talk()
    else:
        g.read_on("failed capture")
        g.can_attack()
    g.page.context.close()

    g = Game(browser)
    smoke.seed(g, url, db, "defeat")
    g.launch(url, signed_in=True)
    attack(g)
    ends_after_ack(g, "You woke up", "defeat")
    assert not g.errors, g.errors
    g.page.context.close()


def run_tab(g):
    """Wild battles have Move, Bag, Swap and Run tabs; Run is the last."""
    r = g.report()["tabs"]["Swap"]
    w = r["Max"]["X"] - r["Min"]["X"]
    return center({"Min": {"X": r["Min"]["X"] + w + 2, "Y": r["Min"]["Y"]}, "Max": {"X": r["Max"]["X"] + w + 2, "Y": r["Max"]["Y"]}})


def desktop_keys(browser, url, db):
    """Keyboard and mouse at 1280x800: the Enter that picks a move isn't read as Continue,
    Enter reads one message, a held Space doesn't read the outcome, and a click does."""
    g = Game(browser, mobile=False)
    smoke.seed(g, url, db, "victory")
    g.launch(url, signed_in=True)
    m = g.report()["moves"][0]["Min"]
    g.read_until(lambda: g.pixel(m["X"] + 4, m["Y"] + 4) == GOLD, "desktop battle menu")
    since = len(g.outgoing)
    move = g.report()["moves"][0]
    for _ in range(12):  # Tab until the first move's edge shows the gold focus ring.
        g.page.keyboard.press("Tab")
        g.page.wait_for_timeout(80)
        if g.pixel(move["Min"]["X"], (move["Min"]["Y"] + move["Max"]["Y"]) // 2) == GOLD:
            break
    else:
        raise AssertionError("Tab never focused the first move")
    g.page.keyboard.down("Enter")
    try:
        wait(g.page, lambda: any(i[0] == ACT_ATTACK for i in g.outgoing[since:]), "Enter picks the focused move")
        d = waiting(g, "first message while Enter is still held", armed=False)
        assert not d["Armed"], "a held Enter disarms Continue"
    finally:
        g.page.keyboard.up("Enter")
    read_one(g, lambda: g.page.keyboard.press("Enter"), "Enter")
    d = waiting(g, "message before a held Space")
    g.page.keyboard.down("Space")
    try:
        wait(g.page, lambda: g.dialogue()["Read"] > d["Read"], "Space reads on")
        d = waiting(g, "outcome under a held Space", armed=False, manual=True, timeout=15)
        stays(g, d, 0.8, "a held Space")
    finally:
        g.page.keyboard.up("Space")
    stays(g, d, 0.4, "releasing a Space held from before the outcome")
    g.press_continue()
    wait(g.page, lambda: g.dialogue()["Steps"] == 0, "a mouse click on Continue reads the outcome")
    overworld(g, "desktop victory")
    assert not g.errors, g.errors
    g.page.context.close()


def auto_text(browser, url, db):
    """Settings -> Battle text -> Auto reads every message, outcomes too, after a pause, with no input."""
    s = Game(browser)
    smoke.seed(s, url, db, "trainer")
    s.launch(url, signed_in=True)
    s.can_talk()
    s.open_settings("Battle text")
    wait(s.page, lambda: s.page.evaluate("localStorage.getItem('lowtide-battle-text')") == "auto", "Auto saved")
    shot(s, "settings-battle-text-auto")
    saved = s.page.evaluate("localStorage.getItem('lowtide-battle-text')")
    s.page.context.close()

    g = Game(browser)
    g.page.add_init_script(f"localStorage.setItem('lowtide-battle-text', {json.dumps(saved)})")
    smoke.seed(g, url, db, "victory")
    g.launch(url, signed_in=True)
    g.can_attack()
    g.bump()
    shown, end = {}, time.monotonic() + 30
    while time.monotonic() < end:
        d = g.dialogue()
        if d["Steps"] == 0 and shown:
            break
        if d["Waiting"]:
            shown.setdefault(d["Read"], [d["Text"], time.monotonic()])
        g.page.wait_for_timeout(50)
    else:
        raise AssertionError(f"Auto battle text stalled: {shown}")
    times = [t for _, t in sorted(shown.values(), key=lambda v: v[1])] + [time.monotonic()]
    assert len(shown) >= 4 and any(t.startswith("Victory!") for t, _ in shown.values()), shown
    gaps = [b - a for a, b in zip(times, times[1:])]
    assert min(gaps) >= 0.8, f"each message stays at least 0.8 s: {gaps}"
    g.can_talk()
    assert not g.errors, g.errors
    g.page.context.close()


def duel(browser, url, db):
    """Ana reads quickly and picks her move while Ryan hasn't read his; Ryan's messages read
    on by themselves, in time for him to choose, without blocking Ana."""
    a, b = Game(browser), Game(browser)
    team = lambda: [pvp_smoke.monster(1, 0, 20, 60), pvp_smoke.monster(2, 1, 20, 60)]
    pvp_smoke.seed(a, url, db, "Ana", {"Map": 0, "X": 6, "Y": 12}, team())
    b_id = pvp_smoke.seed(b, url, db, "Ryan", {"Map": 0, "X": 7, "Y": 12}, team())
    a.launch(url, signed_in=True)
    b.launch(url, signed_in=True)
    pvp_smoke.challenge(a, b, b_id)
    attack(a)
    attack(b)
    turn = b.message(lambda m: (m.get("Result") or {}).get("Beats") and (m.get("Player") or {}).get("Battle"),
                     "first turn resolved", since=0)
    waiting(b, "Ryan's first message")
    shot(b, "duel-slow-reader")
    b_sent = len(b.outgoing)
    attack(a)
    a.player(lambda p: p["Battle"] and p["Battle"]["Waiting"], since=0)
    assert not any(i[0] == ACT_ATTACK for i in b.outgoing[b_sent:]), "Ana's move didn't wait on Ryan's reading"
    # Ryan never presses Continue: his routine messages read on by themselves.
    wait(b.page, lambda: b.dialogue()["Steps"] == 0, "Ryan's messages read on with no input", timeout=40)
    since = len(b.incoming)
    attack(b)
    b.message(lambda m: (m.get("Result") or {}).get("Beats"), "Ryan's move was in time", since=since)
    assert not any((m.get("Result") or {}).get("Duel") for m in b.incoming[since:]), "the duel must not time out"
    assert turn["Player"]["Battle"]["Duel"]
    assert not a.errors and not b.errors, (a.errors, b.errors)
    a.page.context.close()
    b.page.context.close()


def main():
    Path("build").mkdir(exist_ok=True)
    smoke.DISCORD = smoke.FakeDiscord()
    with TemporaryDirectory(dir="build") as tmp, sync_playwright() as pw:
        db = Path(tmp) / "game.db"
        child, url = start(db, free_addr())
        try:
            browser = pw.chromium.launch()
            portrait_touch(browser, url, db)
            reward_summary(browser, url, db)
            endings(browser, url, db)
            desktop_keys(browser, url, db)
            auto_text(browser, url, db)
            duel(browser, url, db)
        finally:
            stop(child)
    print("Passed: routine battle messages read on by themselves, outcomes wait for one Continue by touch, "
          "mouse and keyboard, held and action-picking input don't read an outcome, a run returns with no input, "
          "win, capture and loss end after the outcome is read, Auto battle text, and a slow reader doesn't block a duel.")


if __name__ == "__main__":
    main()
