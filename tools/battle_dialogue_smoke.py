"""Check that battle messages wait for the player to read on in the real client.

Covers keyboard, mouse and touch, held keys and touches, rapid taps, the input that picks
an action, the run, win, capture and loss endings, the Auto battle text setting and a
duel where one rider reads slowly. Run from the repository root after `make`.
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


def waiting(g, name, timeout=10, armed=True):
    """Wait for a fully typed message that waits for Continue and, if armed, accepts input."""
    return wait(g.page, lambda: (lambda d: d if d["Waiting"] and (d["Armed"] or not armed) else None)(g.dialogue()), name, timeout)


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


def ends_after_ack(g, last, name):
    """The final message waits, and the battle stays until it is acknowledged."""
    d = g.read_on(f"{name} messages", until=lambda d: d["Waiting"] and d["Armed"] and d["Text"].startswith(last))
    d = waiting(g, f"{name} outcome")
    stays(g, d, 1.5, f"{name} outcome waits")
    assert g.dialogue()["Steps"] > 0, f"{name}: the battle closed before the outcome was read"
    if g.mobile:
        assert g.pixel(115, g.h - 95) != GOLD, f"{name}: the overworld came back before the outcome was read"
    g.press_continue()
    g.read_on(f"{name} after the outcome")
    if g.mobile:
        g.can_talk()
    else:
        t = g.report()["compact"]["talk"]["Min"]
        g.color(t["X"] + 4, t["Y"] + 4, GOLD, f"{name}: desktop overworld controls")
    return d


def portrait_touch(browser, url, db):
    """Touch: a waiting message, a burst of taps, the dialogue panel, and a held touch."""
    g = Game(browser)
    smoke.seed(g, url, db, "victory")
    g.launch(url, signed_in=True)
    attack(g)
    first = waiting(g, "first message after the attack")
    stays(g, first, 1.5, "the first message waits for Continue")
    shot(g, "waiting-for-continue")
    for _ in range(4):  # A rapid burst reads exactly one message.
        g.tap(*center(g.report()["continue"]))
    wait(g.page, lambda: g.dialogue()["Read"] > first["Read"], "a burst of taps reads on")
    g.page.wait_for_timeout(600)
    assert g.dialogue()["Read"] == first["Read"] + 1, ("burst", first, g.dialogue())

    # A touch that starts before a message waits doesn't read it when lifted.
    d = waiting(g, "second message")
    c = center(g.report()["continue"])
    g.tap(*c)
    wait(g.page, lambda: g.dialogue()["Read"] > d["Read"], "second message read")
    g.down(*c, 3)
    d = waiting(g, "message under a held touch", armed=False)
    stays(g, d, 0.6, "a held touch")
    g.up(3)
    stays(g, d, 0.5, "lifting a touch that started earlier")

    # A tap on the message itself reads on too.
    box = g.report()["dialogue"]
    read_one(g, lambda: g.tap(box["Min"]["X"] + 20, box["Min"]["Y"] + 20), "a tap on the dialogue panel")
    final = ends_after_ack(g, "Victory!", "victory")
    assert "+$17" in final["Text"] and "level 6" in final["Text"], final
    assert not g.errors, g.errors
    g.page.context.close()


def reward_summary(browser, url, db):
    """The victory's rewards wait on screen until read; save the summary screenshot."""
    g = Game(browser)
    smoke.seed(g, url, db, "victory")
    g.launch(url, signed_in=True)
    attack(g)
    read = g.read_on("victory messages", until=lambda d: d["Waiting"] and d["Armed"] and d["Text"].startswith("Victory!"))
    assert any("XP" in t for t in read), read
    shot(g, "reward-summary")
    g.read_on("victory outcome")
    g.can_talk()
    g.page.context.close()


def endings(browser, url, db):
    """Run, capture and defeat on a phone each end only after the outcome is read."""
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
    ends_after_ack(g, "You got away safely.", "run")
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
    d = waiting(g, "capture result")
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
    g.read_on("defeat", until=lambda d: d["Waiting"] and d["Armed"] and d["Text"].startswith("You woke up"))
    ends_after_ack(g, "You woke up", "defeat")
    assert not g.errors, g.errors
    g.page.context.close()


def run_tab(g):
    """Wild battles have Move, Bag, Swap and Run tabs; Run is the last."""
    r = g.report()["tabs"]["Swap"]
    w = r["Max"]["X"] - r["Min"]["X"]
    return center({"Min": {"X": r["Min"]["X"] + w + 2, "Y": r["Min"]["Y"]}, "Max": {"X": r["Max"]["X"] + w + 2, "Y": r["Max"]["Y"]}})


def desktop_keys(browser, url, db):
    """Keyboard and mouse at 1280x800: Enter reads one, a held Enter reads none, and the
    Enter that picks a move doesn't dismiss the first message."""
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
        stays(g, d, 0.8, "the Enter that picked the move")
    finally:
        g.page.keyboard.up("Enter")
    stays(g, d, 0.4, "releasing the Enter that picked the move")
    read_one(g, lambda: g.page.keyboard.press("Enter"), "Enter")
    d = waiting(g, "message before a held Space")
    g.page.keyboard.down("Space")
    wait(g.page, lambda: g.dialogue()["Read"] > d["Read"], "Space reads on")
    try:
        d = waiting(g, "message under a held Space", armed=False)
        stays(g, d, 0.8, "a held Space")
    finally:
        g.page.keyboard.up("Space")
    read_one(g, lambda: g.press_continue(), "a mouse click on Continue")
    ends_after_ack(g, "Victory!", "desktop victory")
    assert not g.errors, g.errors
    g.page.context.close()


def auto_text(browser, url, db):
    """Settings -> Battle text -> Auto reads every message after a pause, with no input."""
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
    assert len(shown) >= 4, shown
    gaps = [b - a for a, b in zip(times, times[1:])]
    assert min(gaps) >= 0.8, f"each message stays at least 0.8 s: {gaps}"
    g.can_talk()
    assert not g.errors, g.errors
    g.page.context.close()


def duel(browser, url, db):
    """Ana reads quickly and picks her move while Ryan hasn't read his; Ryan's messages read
    on by themselves near the end of the turn, in time for him to choose."""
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
    started = time.monotonic()
    first = waiting(b, "Ryan's first message")
    attack(a)
    a.player(lambda p: p["Battle"] and p["Battle"]["Waiting"], since=0)
    now = b.dialogue()
    assert now["Read"] == first["Read"] and now["Waiting"], ("Ryan's unread message must not block Ana", first, now)
    shot(b, "duel-slow-reader")
    # Ryan never presses Continue: his messages read on by themselves as his turn runs out.
    wait(b.page, lambda: b.dialogue()["Steps"] == 0, "Ryan's messages read on near the deadline", timeout=40)
    took = time.monotonic() - started
    assert took >= 15, f"Ryan's messages waited for him until the deadline neared, not {took:.1f} s"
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
    with TemporaryDirectory() as tmp, sync_playwright() as pw:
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
    print("Passed: battle messages wait for one Continue each by touch, mouse and keyboard, held and "
          "action-picking input don't read on, run, win, capture and loss end after the outcome is read, "
          "Auto battle text, and a slow reader doesn't block a duel.")


if __name__ == "__main__":
    main()
