"""A new rider's first minutes, in real browsers at phone (390x844) and desktop (1280x800) sizes.

Each plays as a new guest: Play Now, a starter, one Snare in the Bag, and Coach Remy
wandering on the lawn just below the spawn point showing a "Let’s duel!" bubble that the
server repeats every four seconds. Talking to Remy shows the welcome; accepting starts a battle against one level 3
monster the starter beats by type, and winning counts as any trainer victory.

Right after the starter choice each sees the journey screen once: Start exploring shows
from its first frame, a tap or Enter shows every card at once, Start exploring or a move
key goes straight to the map, and a reload never shows it again.

Run from the repository root after `make`; screenshots go to OPENING_SHOTS (default build/opening).
"""
import os
import time
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import sync_playwright

import browser_smoke as smoke
from browser_smoke import DISABLED as DEEP, GOLD, Game, button_color, center, free_addr, start, stop, wait

SHOTS = Path(os.environ.get("OPENING_SHOTS", "build/opening"))
REMY = 4  # Coach Remy's index among Lowtide's NPCs.
BUBBLE = -1 - REMY  # The client's bubble key for an NPC.
WELCOME = "Welcome to Lowtide! Want to try a friendly duel?"
# Each starter's clearly weaker species on Remy's team: Kelp (Grass), Wisp (Fire), Drift (Water).
EASY = {0: 15, 1: 18, 2: 20}


def tag(g):
    return "390x844" if g.mobile else "1280x800"


def shot(g, name):
    g.page.screenshot(path=SHOTS / f"{name}-{tag(g)}.png")


def ready(g):
    """Wait until the overworld's controls take actions; desktops show the compact ones."""
    r = g.report() if g.mobile else g.report()["compact"]
    smoke.interact_ready(g, r["interact"], "overworld controls enabled")


def interact(g):
    """Talk to whoever the rider faces: Interact on phones, E on desktops."""
    if g.mobile:
        g.interact()
    else:
        wait(g.page, lambda: g.controls()["Interact"], "Remy in reach")
        g.page.keyboard.press("e")


def remy_bubble(g):
    return next((b for b in g.controls()["Bubbles"] or [] if b["Rider"] == BUBBLE), None)


def beckons(g, since=0):
    return [m["NPCEmote"] for m in g.incoming[since:] if m.get("NPCEmote")]


def step_down(g, y):
    """One step south to row y, by D-pad on phones and arrow key on desktops."""
    since = len(g.incoming)
    if g.mobile:
        g.move_until("down", lambda p: p["Y"] == y, "a step south")
    else:
        g.page.keyboard.down("ArrowDown")
        try:
            g.message(lambda m: m.get("Pos") and m["Pos"]["Y"] == y, "a step south", since=since)
        finally:
            g.page.keyboard.up("ArrowDown")
    g.page.wait_for_timeout(400)
    pos = next(m["Pos"] for m in reversed(g.incoming) if m.get("Pos"))
    assert (pos["Map"], pos["X"], pos["Y"]) == (0, 6, y), pos


def guest(browser, url, mobile, size=None):
    g = Game(browser, mobile=mobile)
    if size:
        g.page.set_viewport_size({"width": size[0], "height": size[1]})
    g.page.goto(url)
    g.page.get_by_role("button", name="Play Now").click()
    g.page.locator("canvas").wait_for(timeout=20_000)
    p = g.player(lambda p: True)
    assert not p.get("Party"), "a new rider has no monsters before choosing a starter"
    return g


def pick(g, species):
    """Choose a starter and wait for the journey screen, returning the new party's state and
    a screenshot taken as soon as the screen shows."""
    b = g.report()["starters"][species]
    g.color(b["Min"]["X"] + 6, b["Min"]["Y"] + 6, GOLD, "starter card rendered")
    g.tap(*center(b))
    p = g.player(lambda p: p.get("Party") and p["Party"][0]["Species"] == species)
    since = time.monotonic()
    wait(g.page, g.journey, "the journey screen", timeout=2)
    first = g.shot()
    took = time.monotonic() - since
    # The first card is fully shown 1s in (see internal/client/journey.go); journey() checks
    # that none is yet, so this screenshot shows the screen's first moments.
    assert took < 1, f"the first screenshot took {took:.2f}s"
    assert g.journey() == "animating", "the cards are still fading in"
    return p, first


def at(g, img, x, y):
    k = img.width / g.page.viewport_size["width"]
    px, py = g.xy(x, y)
    return img.getpixel((round(px * k), round(py * k)))


def wells(g, img):
    """Which of the journey cards' icon wells show in full."""
    return [at(g, img, w["Min"]["X"] + 2, (w["Min"]["Y"] + w["Max"]["Y"]) // 2) == DEEP for w in g.report()["journeyWells"]]


def skip(g, how):
    """Show every card at once by tapping the screen away from Start exploring, or Enter."""
    since = time.monotonic()
    if how == "tap":
        w = g.report()["journeyWells"][1]
        g.tap(w["Max"]["X"] + 20, w["Min"]["Y"])
    else:
        g.page.keyboard.press("Enter")
    wait(g.page, lambda: g.journey() == "complete", f"{how} shows every card", timeout=1)
    done = wait(g.page, lambda: (img := g.shot()) and all(wells(g, img)) and img, f"{how} shows every card in full", timeout=1)
    took = time.monotonic() - since
    assert took < 1.5, f"{how} took {took:.2f}s to show every card"
    return done


def journey(g, species):
    """The journey screen: Start exploring at once, a skip, then Start exploring to the map."""
    p, first = pick(g, species)
    start = g.report()["startExploring"]
    assert at(g, first, start["Min"]["X"] + 4, start["Min"]["Y"] + 4) == GOLD, "Start exploring shows from the first frame"
    assert not any(wells(g, first)), "the cards fade in after the screen appears"
    first.save(SHOTS / f"journey-first-{tag(g)}.png")
    skip(g, "tap" if g.mobile else "enter").save(SHOTS / f"journey-complete-{tag(g)}.png")
    g.tap(*center(start))
    wait(g.page, lambda: not g.journey(), "Start exploring goes to the map", timeout=2)
    return p


def journey_sizes(browser, url):
    """The journey screen mid-animation and complete on the smallest phone and in landscape,
    and a move key that closes it and walks."""
    for size in [(320, 568), (844, 390)]:
        g = guest(browser, url, True, size)
        name = f"{size[0]}x{size[1]}"
        _, first = pick(g, 2)
        first.save(SHOTS / f"journey-first-{name}.png")
        g.page.wait_for_timeout(1300)
        assert g.journey() == "animating"
        g.shot().save(SHOTS / f"journey-mid-{name}.png")
        skip(g, "tap").save(SHOTS / f"journey-complete-{name}.png")
        assert not g.errors, g.errors
        g.page.context.close()
    g = guest(browser, url, False)
    _, first = pick(g, 0)
    g.page.wait_for_timeout(1300)
    g.shot().save(SHOTS / "journey-mid-1280x800.png")
    since = len(g.incoming)
    g.page.keyboard.down("ArrowDown")
    try:
        wait(g.page, lambda: not g.journey(), "a move key closes the journey screen", timeout=1)
        g.message(lambda m: m.get("Pos") and (m["Pos"]["X"], m["Pos"]["Y"]) == (6, 13), "a step south", since=since)
    finally:
        g.page.keyboard.up("ArrowDown")
    assert not g.errors, g.errors
    g.page.context.close()


def reload_quietly(g):
    """A reload finds the rider with their partner and never shows the journey screen."""
    since = len(g.incoming)
    g.page.reload()
    g.page.locator("canvas").wait_for(timeout=20_000)
    g.player(lambda p: p.get("Party"), since=since)
    ready(g)
    end = time.monotonic() + 3.5
    while time.monotonic() < end:
        assert not g.journey(), "a returning rider never sees the journey screen"
        g.page.wait_for_timeout(100)


def rider(browser, url, mobile, species):
    g = guest(browser, url, mobile)
    p = journey(g, species)
    assert p["Party"][0]["Level"] == 5, p["Party"][0]
    assert p["Bag"][0] == 1, f"a new rider starts with one Snare: {p['Bag']}"
    assert (p["Pos"]["Map"], p["Pos"]["X"], p["Pos"]["Y"]) == (0, 6, 12), p["Pos"]
    ready(g)
    if mobile:
        reload_quietly(g)

    # Remy beckons from near the spawn point, in a bubble over his head, every four seconds.
    since = len(g.incoming)
    b = wait(g.page, lambda: remy_bubble(g), "Remy's bubble", timeout=6)
    assert b["Text"] == "Let’s duel!", b
    assert b["Box"]["Max"]["Y"] <= b["Above"]["Y"], f"the bubble covers Remy: {b}"
    lw, lh, *_ = g.layout()
    assert b["Box"]["Min"]["X"] >= 0 and b["Box"]["Max"]["X"] <= lw and b["Box"]["Min"]["Y"] >= 0, f"the bubble fits on screen: {b}"
    g.page.wait_for_timeout(300)
    shot(g, "beckon")
    start_t = time.monotonic()
    wait(g.page, lambda: len(beckons(g, since)) >= 3, "three beckons", timeout=13)
    took = time.monotonic() - start_t
    assert all(e == {"Rider": REMY, "Emote": 2, "Map": 0} or e == [REMY, 2, 0] for e in beckons(g, since)), beckons(g, since)
    assert took > 4, f"three beckons came within {took:.1f}s"

    # On the lawn, facing south, the rider waits for Remy's walk to bring him alongside.
    step_down(g, 13)
    step_down(g, 14)
    g.patroller_ahead()
    assert g.npc(REMY) == (6, 15), g.npc(REMY)
    since = len(g.incoming)
    interact(g)
    offer = g.offer(since)
    assert offer["Greeting"] == WELCOME and offer["Name"] == "Coach Remy", offer
    assert (offer["Monsters"], offer["MinLevel"], offer["MaxLevel"]) == (1, 3, 3) and not offer.get("Rematch"), offer
    button_color(g, g.prompt("Challenge"), GOLD, "challenge prompt")
    g.page.wait_for_timeout(500)
    assert remy_bubble(g) is None, "Remy's bubble stays off while he talks"
    shot(g, "welcome")
    assert not any((m.get("Player") or {}).get("Battle") for m in g.incoming[since:]), "talking started a battle"
    g.tap(*center(g.prompt("Challenge")))

    battle = g.message(lambda m: (m.get("Player") or {}).get("Battle"), "the opening battle", since=since)["Player"]["Battle"]
    foes = battle["Foes"]
    assert [(f["Species"], f["Level"]) for f in foes] == [(EASY[species], 3)], foes
    during = len(g.incoming)
    g.can_attack()
    shot(g, "battle")
    # The starter's second move is its element's: twice as strong against this foe.
    while True:
        g.tap(*center(g.report()["moves"][1]))
        g.page.wait_for_timeout(300)
        g.read_on("the turn's messages")
        p = next(m["Player"] for m in reversed(g.incoming) if m.get("Player"))
        if not p.get("Battle"):
            break
        g.can_attack()
    won = next(i for i in range(during, len(g.incoming)) if g.incoming[i].get("Player") and not g.incoming[i]["Player"].get("Battle"))
    assert not [m for m in g.incoming[during:won] if m.get("NPCEmote")], "a battling rider got a beckon"
    assert p["Party"][0]["HP"] > 0, "the starter wins"
    ready(g)
    shot(g, "won")
    # The win counts as any trainer victory: Remy now offers an ordinary rematch.
    g.patroller_ahead()
    since = len(g.incoming)
    interact(g)
    offer = g.offer(since)
    assert offer.get("Rematch") and offer["Monsters"] == 3 and offer["MinLevel"] >= 6, offer
    button_color(g, g.prompt("Rematch"), GOLD, "rematch prompt")
    g.page.wait_for_timeout(500)
    g.tap(*center(g.prompt("Not Now")))
    ready(g)
    assert not g.errors, g.errors
    g.page.context.close()


def main():
    SHOTS.mkdir(parents=True, exist_ok=True)
    smoke.DISCORD = smoke.FakeDiscord()
    with TemporaryDirectory() as tmp, sync_playwright() as pw:
        child, url = start(Path(tmp) / "game.db", free_addr())
        try:
            browser = pw.chromium.launch()
            rider(browser, url, True, 0)
            rider(browser, url, False, 1)
            journey_sizes(browser, url)
        finally:
            stop(child)
    print(f"Passed: new guests at 390x844 and 1280x800 see the journey screen once, skip it by tap or Enter and "
          f"start exploring, or walk away from it, start with one Snare, see Coach Remy beckon near spawn, "
          f"hear his welcome and beat his one level 3 monster; screenshots in {SHOTS}.")


if __name__ == "__main__":
    main()
