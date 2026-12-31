"""Walk into Del Mar's shop and clinic with the compiled game and back out.

The door is drawn ajar and open as the rider steps in, the clerk sells and the nurse heals across
their counters, a second rider waiting in the clinic and the first see each other, the nurse's
line closes when the rider walks away, and leaving puts the rider on the doorstep facing down
while the door shuts behind them. St. Augustine's fort is entered from its bottom edge, and its
Poison Gym through the fort's north wall.

Usage: python3 tools/interior_smoke.py [SHOT_DIR]
"""
import re
import sys
import time
from collections import deque
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import sync_playwright

import anim_smoke as anim
import browser_smoke as smoke

ROOT = Path(__file__).resolve().parents[1]
FIRST_ROOM = 28  # game.FirstRoom
STEPS = {"down": (0, 1), "left": (-1, 0), "right": (1, 0), "up": (0, -1)}
OUT = None


def layout(room):
    """The room's floor plan from internal/game/rooms.go, one string per row."""
    plans = re.findall(r"`\n(#[^`]*)`", (ROOT / "internal/game/rooms.go").read_text())
    return plans[room - FIRST_ROOM].strip("\n").split("\n")


def path(plan, start, goal):
    """The pad directions of a shortest walk over the room's floor."""
    seen = {start: []}
    queue = deque([start])
    while queue:
        x, y = queue.popleft()
        if (x, y) == goal:
            return seen[goal]
        for name, (dx, dy) in STEPS.items():
            n = (x + dx, y + dy)
            if n not in seen and plan[n[1]][n[0]] == "_":
                seen[n] = seen[(x, y)] + [name]
                queue.append(n)
    raise AssertionError(f"no walk from {start} to {goal}")


def walk(g, room, goal):
    """Tap the pad along a shortest path to goal, one step per tap."""
    for _ in range(20):
        pos = next(m["Pos"] for m in reversed(g.incoming) if m.get("Pos"))
        assert pos["Map"] == room, pos
        if (pos["X"], pos["Y"]) == goal:
            return pos
        since = len(g.incoming)
        d = path(layout(room), (pos["X"], pos["Y"]), goal)[0]
        g.tap(*g.pad(d))
        g.message(lambda m: m.get("Pos") and m["Pos"] != pos, f"a step {d} from {pos}", since=since, timeout=8)
        g.page.wait_for_timeout(400)
    raise AssertionError(f"did not reach {goal}")


def open_game(browser, url, db, save, mobile=True, scale=1):
    # A light page keeps frames regular, so each tap of the pad is a single step.
    g = smoke.Game(browser, mobile=mobile, scale=scale)
    g.page.add_init_script(anim.FRAMES)
    smoke.seed_save(g, url, db, save)
    g.page.goto(url + "/?fx")
    g.page.locator("canvas").wait_for(timeout=20_000)
    g.message(lambda m: m.get("Player") is not None, "initial rider", timeout=20)
    if mobile:
        g.can_interact()
    g.page.wait_for_timeout(300)
    return g


def through_door(g, direction, to):
    """Tap the pad toward the door ahead and wait to arrive on map to, reading the effect
    counts each few milliseconds; the door must be drawn ajar and open on the way. Returns
    where the rider arrived."""
    since = len(g.incoming)
    anim.seen(g)
    g.tap(*g.pad(direction))
    fx, arrived, deadline = set(), None, time.monotonic() + 5
    while time.monotonic() < deadline:
        r = anim.seen(g)
        fx |= {k for k in ("DoorAjar", "DoorOpen") if r.get(k)}
        arrived = arrived or next((m["Pos"] for m in g.incoming[since:] if m.get("Pos") and m["Pos"]["Map"] == to), None)
        if arrived and fx == {"DoorAjar", "DoorOpen"}:
            g.page.wait_for_timeout(600)
            return arrived
        g.page.wait_for_timeout(10)
    raise AssertionError(f"through the door to map {to}: saw {fx}, arrived {arrived}")


def rider(hp=48, pos=(0, 7, 10), money=140):
    return {"Party": [{"ID": 1, "Species": 0, "Level": 5, "XP": 125, "HP": hp, "PP": [25, 16, 0, 0]}],
            "NextID": 2, "Bag": [5, 0, 3], "Money": money, "Dir": 3,
            "Pos": {"Map": pos[0], "X": pos[1], "Y": pos[2]}}


def close_panel(g):
    g.tap(*smoke.center(g.report()["back"]))
    g.can_interact()


def leave(g, town, door):
    """Walk out through the door from the arrival tile."""
    since = len(g.incoming)
    out = through_door(g, "down", town)
    assert out == {"Map": town, "X": door[0], "Y": door[1] + 1}, out
    step = next(m for m in g.incoming[since:] if m.get("Pos") == out)
    assert step.get("Dir", 0) == 0, "leaving faces down"  # Dir 0, south, is left out of the message.


def shop(browser, url, db):
    room, door = FIRST_ROOM + 1, (14, 9)
    g = open_game(browser, url, db, rider(pos=(0, door[0], door[1] + 1)), )
    arrival = through_door(g, "up", room)
    walk(g, room, (4, 3))
    since = len(g.incoming)
    g.interact()
    g.message(lambda m: (m.get("Result") or {}).get("Panel") == "shop", "the clerk opens the shop", since=since)
    if OUT:
        g.page.screenshot(path=str(OUT / "interior-shop.png"))
    since = len(g.incoming)
    g.tap(*smoke.center(g.report()["shopBuy"][0]))
    bought = g.player(lambda p: p["Bag"][0] == 6, since=since)
    close_panel(g)
    walk(g, room, (arrival["X"], arrival["Y"]))
    leave(g, 0, door)
    assert not g.errors, g.errors
    g.page.context.close()
    return bought["Money"]


def clinic(browser, url, db):
    room, door = FIRST_ROOM, (7, 9)
    b = open_game(browser, url, db, rider(pos=(room, 7, 4)), mobile=False)
    ben = b.incoming[0]["Player"]["ID"]
    a = open_game(browser, url, db, rider(hp=9, pos=(0, door[0], door[1] + 1)))
    ana = a.incoming[0]["Player"]["ID"]
    arrival = through_door(a, "up", room)
    a.message(lambda m: any(n["ID"] == ben for n in m.get("Nearby", [])), "the waiting rider is in view")
    b.message(lambda m: any(n["ID"] == ana for n in m.get("Nearby", [])), "the rider who walked in is in view")
    walk(a, room, (5, 3))
    since = len(a.incoming)
    a.interact()
    healed = a.message(lambda m: "fully restored" in ((m.get("Result") or {}).get("Text") or ""), "the nurse heals", since=since)
    assert healed["Result"]["Speaker"] == "Nurse Jo", healed["Result"]
    assert healed["Player"]["Party"][0]["HP"] > 9, healed["Player"]["Party"]
    assert healed["Player"]["Respawn"] == {"Map": room, "X": 5, "Y": 3}, healed["Player"].get("Respawn")
    a.page.wait_for_timeout(1500)
    if OUT:
        a.page.screenshot(path=str(OUT / "del-mar-clinic-two-players.png"))
    a.can_interact()
    assert "fully restored" in a.dialogue()["Notice"], a.dialogue()
    walk(a, room, (5, 4))
    smoke.wait(a.page, lambda: a.dialogue()["Notice"] == "", "the nurse's line closes when the rider walks away")
    walk(a, room, (arrival["X"], arrival["Y"]))
    leave(a, 0, door)
    b.message(lambda m: ana in (m.get("Left") or []), "the rider who left is gone from the clinic")
    for g in (a, b):
        assert not g.errors, g.errors
        g.page.context.close()


def step(g, direction, name):
    """Tap the pad once and return the message with the rider's new position."""
    pos = next(m["Pos"] for m in reversed(g.incoming) if m.get("Pos"))
    since = len(g.incoming)
    g.tap(*g.pad(direction))
    moved = g.message(lambda m: m.get("Pos") and m["Pos"] != pos, name, since=since, timeout=8)
    # Going through a door fades the map out and in before the pad moves the rider again.
    g.page.wait_for_timeout(1200 if moved["Pos"]["Map"] != pos["Map"] else 400)
    return moved


def fort(browser, url, db):
    """St. Augustine's fort door opens at the interior's bottom edge: the rider arrives
    facing up and leaves onto the tile in front of the door facing down. The Poison Gym lies
    beyond the fort's north wall: walking up the fort through its back door arrives at the
    gym's bottom edge still facing up, and walking down out of the gym arrives just inside
    the fort's north doorway facing down."""
    town, room, gym, door = 12, 26, 24, (24, 11)
    g = open_game(browser, url, db, rider(pos=(town, door[0], door[1] + 1)))
    since = len(g.incoming)
    g.tap(*g.pad("up"))
    inside = g.message(lambda m: (m.get("Pos") or {}).get("Map") == room, "into the fort", since=since)
    assert inside["Pos"] == {"Map": room, "X": 8, "Y": 12} and inside.get("Dir") == 3, inside
    g.page.wait_for_timeout(800)
    if OUT:
        g.page.screenshot(path=str(OUT / "fort-entry.png"))
    for y in range(11, 0, -1):
        moved = step(g, "up", f"up the fort to row {y}")
        assert moved["Pos"] == {"Map": room, "X": 8, "Y": y}, moved
    moved = step(g, "up", "through the north doorway into the gym")
    assert moved["Pos"] == {"Map": gym, "X": 8, "Y": 13} and moved.get("Dir") == 3, moved
    if OUT:
        g.page.screenshot(path=str(OUT / "fort-gym-arrival.png"))
    moved = step(g, "down", "out of the gym into the fort")
    assert moved["Pos"] == {"Map": room, "X": 8, "Y": 1} and moved.get("Dir", 0) == 0, moved
    if OUT:
        g.page.screenshot(path=str(OUT / "fort-north-doorway.png"))
    # Walk away from the doorway and back through it, then down and out of the fort.
    moved = step(g, "down", "away from the north doorway")
    assert moved["Pos"] == {"Map": room, "X": 8, "Y": 2}, moved
    step(g, "up", "back to the north doorway")
    moved = step(g, "up", "into the gym again")
    assert moved["Pos"] == {"Map": gym, "X": 8, "Y": 13} and moved.get("Dir") == 3, moved
    step(g, "down", "out of the gym again")
    for y in range(2, 13):
        moved = step(g, "down", f"down the fort to row {y}")
        assert moved["Pos"] == {"Map": room, "X": 8, "Y": y}, moved
    since = len(g.incoming)
    g.tap(*g.pad("down"))
    out = g.message(lambda m: (m.get("Pos") or {}).get("Map") == town, "out of the fort", since=since)
    assert out["Pos"] == {"Map": town, "X": door[0], "Y": door[1] + 1} and out.get("Dir", 0) == 0, out
    assert not g.errors, g.errors
    g.page.context.close()


def main():
    global OUT
    if len(sys.argv) > 1:
        OUT = Path(sys.argv[1])
        OUT.mkdir(parents=True, exist_ok=True)
    Path("build").mkdir(exist_ok=True)
    smoke.DISCORD = smoke.FakeDiscord()
    started = time.monotonic()
    try:
        with TemporaryDirectory(dir="build") as tmp, sync_playwright() as pw:
            db = Path(tmp) / "game.db"
            child, url = smoke.start(db, smoke.free_addr())
            try:
                browser = pw.chromium.launch()
                money = shop(browser, url, db)
                print(f"Shop: walked in through the opening door, bought a Snare ({money} coins left) "
                      "and walked out through it onto the doorstep.")
                clinic(browser, url, db)
                print("Clinic: two riders saw each other, the nurse healed across the counter and set "
                      "the respawn there, her line closed as the rider walked away, and the rider walked "
                      "out onto the doorstep.")
                fort(browser, url, db)
                print("Fort: entered from the bottom edge facing up, walked north through the back door "
                      "into the Poison Gym's bottom edge facing up, back out facing down and out of the fort.")
            finally:
                smoke.stop(child)
    finally:
        smoke.DISCORD.shutdown()
        smoke.DISCORD.server_close()
    print(f"Passed: shop, clinic and fort interiors in {time.monotonic() - started:.0f} s.")


if __name__ == "__main__":
    main()
