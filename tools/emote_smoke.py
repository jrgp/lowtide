"""Emotes between real riders in browser contexts, at phone and desktop sizes.

Two riders stand together in Lowtide and a third waits in Key Largo's clinic. The phone pair
(390x844) emote by touch and the desktop pair (1280x800) by mouse and keyboard. Both riders on
the map see each emote as a bubble above the sender's nameplate, a newer emote replaces the
bubble, it goes after five seconds, Esc and tapping outside close the menu without sending,
and the rider on the other map never receives one.

Run from the repository root after `make`; screenshots go to EMOTE_SHOTS (default build/emote).
"""
import os
import time
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import sync_playwright

import browser_smoke as smoke
from browser_smoke import Game, center, free_addr, start, stop, wait
from pvp_smoke import seed
from readme_screenshots import monster

EMOTE = 17  # protocol.Emote
ACT_EMOTE = 38
EMOTES = ["Hi!", "Follow me!", "Let’s duel!", "Nice!", "Good game!"]
ELSEWHERE = {"Map": 30, "X": 6, "Y": 4}  # Key Largo's clinic, in front of the counter.


def rider(browser, size):
    g = Game(browser, mobile=size != (1280, 800))
    g.page.set_viewport_size({"width": size[0], "height": size[1]})
    return g


def controls(g):
    """The overworld's controls: desktops hide the D-pad, so theirs are the compact ones."""
    return g.report() if g.mobile else g.report()["compact"]


def state(g):
    return g.controls()


def riders_bubbles(g):
    """The riders' bubbles in drawing order, leaving out Coach Remy's beckons near spawn."""
    return [b for b in state(g)["Bubbles"] or [] if b["Rider"] > 0]


def bubbles(g):
    return {b["Rider"]: b for b in riders_bubbles(g)}


def shows(g, rider_id, text, name):
    """Wait until g draws text in rider_id's bubble, above their nameplate."""
    b = wait(g.page, lambda: (bubbles(g).get(rider_id) or {}).get("Text") == text and bubbles(g)[rider_id], name)
    assert b["Box"]["Max"]["Y"] <= b["Above"]["Y"], f"{name}: the bubble {b} covers the nameplate"
    return b


def emotes_sent(g, since):
    return [i for i in g.outgoing[since:] if i[0] == ACT_EMOTE]


def open_menu(g, keyboard=False):
    if keyboard:
        g.page.keyboard.press("t")
    else:
        g.tap(*center(controls(g)["emote"]))
    wait(g.page, lambda: state(g)["Emoting"], "emote menu open")
    g.page.wait_for_timeout(100)


def closed_without_sending(g, close, name):
    since = len(g.outgoing)
    open_menu(g)
    close()
    wait(g.page, lambda: not state(g)["Emoting"], f"{name} closes the menu")
    g.page.wait_for_timeout(300)
    assert not emotes_sent(g, since), f"{name} sent an emote"


def pick(g, i):
    """Choose preset i from the open menu by tap or click; returns the time A sent it."""
    since = len(g.outgoing)
    g.tap(*center(controls(g)["emoteMenu"][i]))
    wait(g.page, lambda: emotes_sent(g, since), "emote sent")
    assert emotes_sent(g, since)[0][1] == i, emotes_sent(g, since)
    return time.monotonic()


def ready(g):
    smoke.interact_ready(g, controls(g)["interact"], "overworld controls enabled")


def pair(browser, url, db, size, names, files, c, c_id):
    a, b = rider(browser, size), rider(browser, size)
    party = [monster(1, 0, 12, [0, 1])]
    a_id = seed(a, url, db, names[0], {"Map": 0, "X": 6, "Y": 12}, party)
    b_id = seed(b, url, db, names[1], {"Map": 0, "X": 8, "Y": 12}, party)
    for g in (a, b):
        g.launch(url, signed_in=True)
        ready(g)
    tag = f"{size[0]}x{size[1]}"
    c_since = len(c.incoming)

    if a.mobile:
        closed_without_sending(a, lambda: a.tap(120, 60), "tapping outside")
        open_menu(a)
    else:
        closed_without_sending(a, lambda: a.page.keyboard.press("Escape"), "Escape")
        open_menu(a, keyboard=True)
    a.page.screenshot(path=f"{files}/menu-{tag}.png")
    if a.mobile:
        sent = pick(a, 0)
        text = EMOTES[0]
    else:
        # Keyboard: T focused the first preset; two downs reach the third.
        since = len(a.outgoing)
        a.page.keyboard.press("ArrowDown")
        a.page.keyboard.press("ArrowDown")
        a.page.keyboard.press("Enter")
        wait(a.page, lambda: emotes_sent(a, since), "keyboard emote sent")
        assert emotes_sent(a, since)[0][1] == 2, emotes_sent(a, since)
        sent, text = time.monotonic(), EMOTES[2]
    for g in (a, b):
        shows(g, a_id, text, f"{names[0]}'s {text} at {tag}")
        assert not state(g)["Emoting"]

    # B answers with the mouse or a tap; both bubbles show on both screens.
    open_menu(b)
    pick(b, 4)
    for g in (a, b):
        shows(g, b_id, EMOTES[4], f"{names[1]}'s Good game! at {tag}")
        assert a_id in bubbles(g) and riders_bubbles(g)[-1]["Rider"] == b_id, "the newest bubble goes on top"
    b.page.screenshot(path=f"{files}/bubbles-{tag}-{names[1]}.png")
    a.page.screenshot(path=f"{files}/bubbles-{tag}-{names[0]}.png")

    # A newer emote replaces A's bubble and restarts its five seconds.
    open_menu(a)
    sent = pick(a, 3)
    for g in (a, b):
        shows(g, a_id, EMOTES[3], f"{names[0]}'s replacement at {tag}")
    b.page.screenshot(path=f"{files}/replaced-{tag}.png")
    wait(b.page, lambda: time.monotonic() - sent > 4, "four seconds", timeout=6)
    assert a_id in bubbles(b), "the bubble lasts five seconds"
    wait(b.page, lambda: a_id not in bubbles(b) and a_id not in bubbles(a), "the bubble expires", timeout=4)
    gone = time.monotonic() - sent
    assert 4.5 < gone < 6.5, f"the bubble went after {gone:.1f}s"
    b.page.screenshot(path=f"{files}/expired-{tag}.png")

    assert not [m for m in c.incoming[c_since:] if m.get("Kind") == EMOTE], "an emote reached another map"
    assert not state(c)["Bubbles"], "a rider on another map shows a bubble"
    for g in (a, b):
        assert not g.errors, g.errors
        assert not [m for m in g.incoming if m.get("Kind") == 3], [m for m in g.incoming if m.get("Kind") == 3]
    a.page.context.close()
    b.page.context.close()
    return a_id, b_id


def main():
    files = Path(os.environ.get("EMOTE_SHOTS", "build/emote"))
    files.mkdir(parents=True, exist_ok=True)
    smoke.DISCORD = smoke.FakeDiscord()
    with TemporaryDirectory() as tmp, sync_playwright() as pw:
        db = Path(tmp) / "game.db"
        child, url = start(db, free_addr())
        try:
            browser = pw.chromium.launch()
            c = rider(browser, (390, 844))
            c_id = seed(c, url, db, "Cy", ELSEWHERE, [monster(1, 0, 12, [0, 1])])
            c.launch(url, signed_in=True)
            ready(c)
            # C's own emote reaches C, so C does get emotes from its own map.
            open_menu(c)
            pick(c, 1)
            shows(c, c_id, EMOTES[1], "Cy's own bubble")
            pair(browser, url, db, (390, 844), ("Ana", "Ben"), files, c, c_id)
            pair(browser, url, db, (1280, 800), ("Cora", "Dev"), files, c, c_id)
            assert not c.errors, c.errors
        finally:
            stop(child)
    print(f"Passed: emotes by touch at 390x844 and by mouse and keyboard at 1280x800, replacement, "
          f"5 s expiry and map-local delivery; screenshots in {files}.")


if __name__ == "__main__":
    main()
