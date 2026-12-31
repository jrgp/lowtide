"""Check the overworld animations in the compiled game and time frames while they play.

Opens the game with ?fx, which counts the effects each frame draws (see internal/client/fxdebug.go),
then walks through a door and back out, talks to a townsperson, watches local and remote riders
stir tall grass and measures requestAnimationFrame intervals in Tahoe's snow and on Key Largo's
shore. Pass a directory to also save mid-animation screenshots there as anim-*.png.
"""
import json
import os
import statistics
import sys
import time
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import sync_playwright

import browser_smoke as smoke
from screenshots import place

FRAMES = """
window.frameTimes = [];
requestAnimationFrame(function tick(t) {
    if (window.frameTimes.length < 20000) window.frameTimes.push(t);
    requestAnimationFrame(tick);
});
"""

OUT = None
# With --perf only frame times are measured, so a build without the ?fx hook can be compared.
PERF = "--perf" in sys.argv


def open_at(browser, url, db, m, x, y, facing, clock=False):
    # A phone's pixel density, so one artwork pixel covers whole device pixels as on an iPhone.
    g = smoke.Game(browser, scale=float(os.environ.get("ANIM_SCALE", 3)))
    g.page.add_init_script(FRAMES)
    if clock:
        g.page.clock.install()
    place(g, url, db, ("anim", m, x, y, facing))
    g.page.goto(url + "/?fx")
    g.page.locator("canvas").wait_for(timeout=20_000)
    g.message(lambda m: m.get("Player") is not None, "initial rider", timeout=20)
    g.can_interact()
    g.page.wait_for_timeout(300)
    seen(g)
    if clock:
        # From here the page's clock only moves when step does, so screenshots catch exact frames.
        g.page.clock.pause_at(int(time.time() * 1000) + 1000)
        g.fake = 0
    return g


def step(g, ms=17):
    """Advance a paused page by about a frame, letting real network traffic in between."""
    g.page.clock.run_for(ms)
    g.fake += ms
    g.page.wait_for_timeout(25)
    return seen(g)


def seen(g):
    if PERF:
        return {}
    return json.loads(g.page.evaluate("window.lowtideFX()"))


def shot(g, name):
    if OUT:
        g.page.screenshot(path=str(OUT / f"anim-{name}.png"))


def hold(g, direction, ms):
    pid = g.next_touch()
    g.down(*g.pad(direction), pid)
    g.page.wait_for_timeout(ms)
    g.up(pid)


def frame_times(g, walk=None):
    """The median, 95th percentile and worst rAF interval over about 3 seconds."""
    g.page.evaluate("window.frameTimes = []")
    if walk:
        for direction in walk:
            hold(g, direction, 1000)
            g.page.wait_for_timeout(150)
    else:
        g.page.wait_for_timeout(3000)
    t = g.page.evaluate("window.frameTimes")
    gaps = sorted(b - a for a, b in zip(t, t[1:]))
    return f"{statistics.median(gaps):.1f}/{gaps[int(.95 * (len(gaps) - 1))]:.1f}/{gaps[-1]:.1f} ms over {len(gaps)} frames"


def walk_in(g, room):
    """Step up through the door ahead into map room, frame by frame; the door opens as the
    rider steps in. Returns where the rider arrived."""
    since = len(g.incoming)
    pid = g.next_touch()
    g.down(*g.pad("up"), pid)
    order, inside = [], None
    for i in range(120):
        r = step(g)
        # Held for a few frames so the game's update sees the press, but released within a step.
        g.up(pid) if i == 3 else None
        if r["DoorAjar"] and "ajar" not in order and not order:
            order.append("ajar")
            shot(g, "door-enter-ajar")
        if r["DoorOpen"] and r["WalkIn"] and "open" not in order:
            order.append("open")
            shot(g, "door-enter-open")
        inside = next((m["Pos"] for m in g.incoming[since:] if m.get("Pos") and m["Pos"]["Map"] == room), None)
        if inside and r["Frames"] and not r["DoorOpen"] and not r["DoorAjar"] and "open" in order:
            break
    assert order == ["ajar", "open"], "the door opens as the rider steps in: %s" % order
    assert inside, "the server moved the rider inside"
    return inside


def walk_out(g, town):
    """Step down through the door behind into map town; the door opens and shuts behind the
    rider. Returns how long the door stayed open."""
    since = len(g.incoming)
    pid = g.next_touch()
    g.down(*g.pad("down"), pid)
    order, start = [], None
    for i in range(160):
        r = step(g)
        g.up(pid) if i == 3 else None
        outside = any(m.get("Pos") and m["Pos"]["Map"] == town for m in g.incoming[since:])
        if r["DoorOpen"] and order in ([], ["open"]):
            # The door opens under the fade in; the last open frame is the clearest.
            if not order:
                order.append("open")
                start = g.fake
            shot(g, "door-exit-open")
        elif r["DoorAjar"] and "open" in order and "closing" not in order:
            order.append("closing")
            shot(g, "door-exit-closing")
        elif outside and order and not r["DoorOpen"] and not r["DoorAjar"]:
            order.append("shut")
            shot(g, "door-exit-shut")
            break
    assert order == ["open", "closing", "shut"], "the door opens and shuts behind the rider: %s" % order
    assert g.fake - start <= 400, "the door closes promptly"
    return g.fake - start


def doors(browser, url, db):
    """Walk into Key Largo's gym and back out, frame by frame."""
    g = open_at(browser, url, db, 2, 26, 9, 3, clock=True)
    shot(g, "door-shut")
    inside = walk_in(g, 7)
    entered = g.fake
    for _ in range(40):
        step(g)
    shut = walk_out(g, 2)
    assert not g.errors, g.errors
    g.page.context.close()
    return inside, entered, shut


def npc(browser, url, db):
    g = open_at(browser, url, db, 2, 29, 10, 1)
    # Rafe strolls the dock; standing in his way, the rider catches him when he comes home.
    smoke.wait(g.page, lambda: g.npc(1) == (28, 10), "Rafe home", timeout=30)
    g.interact()
    g.message(lambda m: (m.get("Result") or {}).get("Speaker") == "Dockhand Rafe", "Rafe answers")
    g.page.wait_for_timeout(250)
    shot(g, "npc-facing")
    report = seen(g)
    assert report["Facing"].get("Dockhand Rafe") == 2, report
    assert not g.errors, g.errors
    g.page.context.close()
    return report["Facing"]


def grass(browser, url, db):
    """One rider steps into Sunline's tall grass while another watches from beside it."""
    watcher = open_at(browser, url, db, 1, 19, 6, 2, clock=True)
    walker = open_at(browser, url, db, 1, 19, 5, 2, clock=True)
    for _ in range(10):
        step(watcher)
    since = len(walker.incoming)
    pid = walker.next_touch()
    walker.down(*walker.pad("right"), pid)
    local = remote = 0
    for _ in range(60):
        r = step(walker)
        if pid in walker.points and any(m.get("Pos") for m in walker.incoming[since:]):
            walker.up(pid)
        local += r["Rustle"] > 0
        if local == 5 and r["Rustle"]:
            shot(walker, "grass-local")  # halfway into the grass
        r = step(watcher)
        remote += r["Rustle"] > 0
        if remote == 5 and r["Rustle"]:
            shot(watcher, "grass-remote")
        if local and remote and not r["Rustle"]:
            break
    walker.up(pid) if pid in walker.points else None
    assert local, "the rider's own step rustles the grass"
    assert remote, "a remote rider's steps rustle the grass"
    for g in (watcher, walker):
        assert not g.errors, g.errors
        g.page.context.close()
    return local, remote


def water(browser, url, db):
    g = open_at(browser, url, db, 2, 12, 14, 0)
    g.page.wait_for_timeout(1500)
    shot(g, "water")
    report = seen(g)
    assert PERF or report["Foam"] and report["Ripple"], report
    idle = frame_times(g)
    walking = frame_times(g, ["right", "left", "right"])
    assert not g.errors, g.errors
    g.page.context.close()
    return idle, walking


def snow(browser, url, db):
    g = open_at(browser, url, db, 13, 10, 11, 2)
    g.page.wait_for_timeout(800)
    shot(g, "snow")
    report = seen(g)
    assert PERF or 20 <= report["Flakes"] <= 40, report
    idle = frame_times(g)
    walking = frame_times(g, ["right", "left", "right"])
    if not PERF:
        inside = open_at(browser, url, db, 27, 1, 7, 2)
        assert seen(inside)["Flakes"] == 0, "no snow indoors"
        inside.page.context.close()
    assert not g.errors, g.errors
    g.page.context.close()
    return report.get("Flakes"), idle, walking


def sway(browser, url, db):
    g = open_at(browser, url, db, 4, 8, 5, 1)
    for i in range(40):
        g.page.wait_for_timeout(100)
        report = seen(g)
        if report["Sway"]:
            shot(g, "sway")
            break
    else:
        raise AssertionError("no plant swayed in 4 seconds")
    assert not g.errors, g.errors
    g.page.context.close()


def main():
    global OUT
    args = [a for a in sys.argv[1:] if a != "--perf"]
    if args:
        OUT = Path(args[0])
        OUT.mkdir(parents=True, exist_ok=True)
    Path("build").mkdir(exist_ok=True)
    smoke.DISCORD = smoke.FakeDiscord()
    try:
        with TemporaryDirectory(dir="build") as tmp, sync_playwright() as pw:
            db = Path(tmp) / "game.db"
            child, url = smoke.start(db, smoke.free_addr())
            try:
                browser = pw.chromium.launch()
                if PERF:
                    print("Key Largo frame times (median/p95/max): idle %s; walking %s" % water(browser, url, db))
                    print("Tahoe frame times (median/p95/max): idle %s; walking %s" % snow(browser, url, db)[1:])
                    return
                inside, entered, shut = doors(browser, url, db)
                print(f"Doors: opened, then showed the rider inside at {inside} {entered} ms after the step; "
                      f"on the way out the door shut {shut} ms after it opened.")
                print(f"NPC facing: {npc(browser, url, db)}")
                print("Grass rustle frames: local %d, remote %d" % grass(browser, url, db))
                sway(browser, url, db)
                print("Sway: a plant leaned.")
                idle, walking = water(browser, url, db)
                print(f"Key Largo frame times (median/p95/max): idle {idle}; walking {walking}")
                flakes, idle, walking = snow(browser, url, db)
                print(f"Tahoe ({flakes} flakes) frame times (median/p95/max): idle {idle}; walking {walking}")
            finally:
                smoke.stop(child)
    finally:
        smoke.DISCORD.shutdown()
        smoke.DISCORD.server_close()
    print("Passed: doors, NPC facing, local and remote grass, sway, water and snow.")


if __name__ == "__main__":
    main()
