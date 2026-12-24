"""Capture README screenshots from the compiled game, or curate guide smoke captures.

Runs the real server on a temporary database with the test-only fake Discord, seeds a
mid-game save, and drives the real WASM client in Chromium at a phone-shaped viewport.
The 480x1041 viewport at a device pixel ratio of 4/3 draws the map's artwork 1:1, so no map
pixel is resampled.

Usage: python3 tools/readme_screenshots.py [--guide] [OUTPUT_DIR]
       (default docs/screenshots; --guide uses fresh browser, appearance, travel, PvP, layout, emblem, challenge and switch smokes)
"""
import argparse
import hashlib
import io
import json
import math
import re
import sqlite3
from pathlib import Path
from tempfile import TemporaryDirectory

from PIL import Image, ImageChops
from playwright.sync_api import sync_playwright

import browser_smoke as smoke
from screenshots import SCALE, VIEWPORT

ROOT = Path(__file__).resolve().parent.parent
GUIDE_SHOTS = {
    "del-mar": "town-mobile",
    "controls": "layout-compact-1280x800",
    "menu": "menu-mobile",
    "settings": "settings-mobile",
    "shop": "shop-mobile",
    "wild-battle": "wild-mobile",
    "type-emblem": "emblems-after-tooltip-wild-foe",
    "switch": "switch-after-voluntary-wild-390x844",
    "challenge": "npc-confirm-gym-leader-390x844",
    "snare": "snare-mobile",
    "atlas": "travel-atlas-portrait",
    "local-map": "atlas-local-mobile",
    "flying-gym": "flying-gym-portrait",
    "nickname": "nickname-landscape",
    "directory": "directory-portrait",
    "duel": "pvp-result-winner-landscape",
    "streak": "layout-streak-390x844",
    "player-travel": "travel-online-landscape",
}
MOVE_PP = [int(pp) for pp in re.findall(r'^\s*\{"[^"]+", \w+, \d+, \d+, (\d+),', (ROOT / "internal/game/content.go").read_text(), re.M)]
BASE_HP = {0: 28, 1: 30, 2: 31} | {s[0]: s[4][0] for s in json.loads((ROOT / "internal/game/roster.json").read_text())}


def monster(ident, species, level, moves, hp=None):
    full = BASE_HP[species] + 4 * level
    return {"ID": ident, "Species": species, "Level": level, "XP": level * 9, "HP": full if hp is None else hp,
            "PP": [MOVE_PP[m] for m in moves] + [0] * (4 - len(moves)), "Learned": [m + 1 for m in moves] + [0] * (4 - len(moves))}


def save(name, look, where, **extra):
    m, x, y, facing = where
    caught = [0, 1, 2, 13, 27, 15, 11, 26]
    party = [monster(1, 2, 16, [6, 7, 0, 1]), monster(2, 13, 14, [0, 4, 5]), monster(3, 0, 13, [0, 2, 3, 1])]
    return {"Name": name, "Appearance": look, "Party": party, "NextID": 4, "Bag": [6, 2, 3], "Money": 860,
            "Pos": {"Map": m, "X": x, "Y": y}, "Dir": facing, "Badges": [True] * 7,
            "Visits": (1 << 28) - 1, "Seen": (1 << 64) - 1, "SeenHigh": (1 << 16) - 1,
            "Caught": sum(1 << s for s in caught)} | extra


def seed(game, url, db, state, records=()):
    ctx = game.page.context
    smoke.DISCORD.user = game.user
    assert ctx.request.get(url + "/auth/discord/login").ok
    token = next(c["value"] for c in ctx.cookies() if c["name"] == "lowtide_session")
    digest = hashlib.sha256(bytes.fromhex(token)).digest()
    with sqlite3.connect(db) as conn:
        player = conn.execute("SELECT player_id FROM sessions WHERE token_hash=?", (digest,)).fetchone()[0]
    smoke.import_save(db, player, state)
    if records:
        with sqlite3.connect(db) as conn:
            conn.executemany(
                """INSERT INTO player_gym_records
                   (player_id, gym_id, wins, losses, current_streak, longest_streak, recent_history)
                   VALUES (?, ?, ?, ?, ?, ?, ?)""",
                [(player, *record[:5], json.dumps(record[5])) for record in records],
            )


def rider(browser, url, db, state, records=()):
    g = smoke.Game(browser, scale=SCALE)
    g.page.set_viewport_size(VIEWPORT)
    if state is None:
        g.launch(url)
    else:
        seed(g, url, db, state, records)
        g.launch(url, signed_in=True)
    return g


def keep(g, out, name):
    raw = g.page.screenshot()
    img = Image.open(io.BytesIO(raw)).convert("RGB")
    size = g.page.viewport_size
    assert img.size == (round(size["width"] * SCALE), round(size["height"] * SCALE)), img.size
    if img.getcolors(256):
        img = img.quantize(colors=256, method=Image.Quantize.MAXCOVERAGE, dither=Image.Dither.NONE)
        assert img.convert("RGB").tobytes() == Image.open(io.BytesIO(raw)).convert("RGB").tobytes()
    img.save(out / f"{name}.png", optimize=True)
    assert not g.errors, g.errors


def logo(out):
    """Cut the LOWTIDE wordmark, on its top-bar background, out of a game screenshot."""
    img = Image.open(out / "key-largo.png").convert("RGB")
    k = 2 * SCALE  # screenshot pixels per interface pixel
    bar = img.crop((0, 0, img.width, math.ceil(23 * k)))
    gold = Image.new("RGB", bar.size, (245, 188, 121))
    found = ImageChops.difference(bar, gold).convert("L").point(lambda v: 255 * (v == 0)).getbbox()
    if found is None:
        # Narrow portrait top bars leave the wordmark out; keep the logo already cut.
        assert (out / "logo.png").exists(), "no wordmark to cut the logo from"
        return
    # Sample the middle of each interface pixel to undo the canvas's scale.
    left, top = int(found[0] / k), int(found[1] / k)
    right, bottom = math.ceil(found[2] / k), math.ceil(found[3] / k)
    mark = Image.new("RGB", (right - left, bottom - top))
    for y in range(mark.height):
        for x in range(mark.width):
            mark.putpixel((x, y), img.getpixel((int((left + x + .5) * k), int((top + y + .5) * k))))
    pad = 6
    # Pad with the bar's own color so neighboring top-bar controls stay out of the logo.
    word = Image.new("RGB", (mark.width + 2 * pad, mark.height + pad + 2), bar.getpixel((2, 2)))
    word.paste(mark, (pad, pad // 2 + 1))
    word.resize((word.width * 4, word.height * 4), Image.Resampling.NEAREST).save(out / "logo.png", optimize=True)


def guide(browser, url, db, out):
    for name, capture in GUIDE_SHOTS.items():
        with Image.open(ROOT / "build" / f"{capture}.png") as img:
            # Optimize without resampling or losing any of the original canvas pixels.
            img.convert("RGB").save(out / f"guide-{name}.png", optimize=True)

    g = rider(browser, url, db, save("Marisol", 32, (4, 15, 14, 3)))  # Palmetto's south side street
    g.can_talk()
    g.page.wait_for_timeout(500)
    keep(g, out, "guide-intersection")
    g.page.context.close()

    g = rider(browser, url, db, save("Marisol", 32, (0, 10, 11, 2)))
    g.can_talk()
    g.tap(141, g.h - 54)  # Party
    g.color(9, 32, (37, 58, 65), "Party panel")
    g.tap(100, 100)  # Select the lead monster to show its XP.
    g.page.set_viewport_size({"width": 844, "height": 390})
    g.color(20, 92, smoke.GOLD, "selected lead in landscape")
    keep(g, out, "guide-party")
    g.page.context.close()
    print(f"Wrote {len(GUIDE_SHOTS) + 2} guide screenshots to {out}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--guide", action="store_true", help="optimize guide captures previously produced by the smokes")
    parser.add_argument("output", nargs="?", type=Path, default=ROOT / "docs/screenshots")
    args = parser.parse_args()
    out = args.output
    out.mkdir(parents=True, exist_ok=True)
    smoke.DISCORD = smoke.FakeDiscord()
    with TemporaryDirectory(dir=ROOT / "build") as tmp, sync_playwright() as pw:
        db = Path(tmp) / "game.db"
        child, url = smoke.start(db, smoke.free_addr())
        try:
            browser = pw.chromium.launch()
            if args.guide:
                guide(browser, url, db, out)
                return

            g = rider(browser, url, db, save("Marisol", 32, (2, 20, 12, 3)))
            g.can_talk()
            g.page.wait_for_timeout(500)
            keep(g, out, "key-largo")
            logo(out)
            g.page.context.close()

            g = rider(browser, url, db, save("Marisol", 32, (0, 10, 11, 2)))
            g.can_talk()
            g.open_menu("Guide")
            g.page.wait_for_timeout(400)
            keep(g, out, "badge-guide")
            g.page.context.close()

            g = rider(browser, url, db, save("Marisol", 32, (0, 10, 11, 2)))
            g.can_talk()
            g.open_menu("Collection")
            g.tap(202, 77)
            g.tap(202, 77)  # Page to the entry for Buzz, an Electric species
            g.tap(75, 126)  # Select Buzz
            g.page.wait_for_timeout(300)
            keep(g, out, "monster-guide")
            g.page.context.close()

            state = save("Marisol", 32, (22, 7, 9, 3))
            state["Party"] = [monster(1, 50, 26, [50, 52, 54, 79])]
            state["NextID"] = 2
            state["Badges"] = [True, True, True, False, False, False, False]
            g = rider(browser, url, db, state)
            g.can_talk()
            g.challenge()  # Challenge the Electric Gym's warm-up trainer
            g.player(lambda p: p.get("Battle"), since=0)
            g.can_attack()
            g.page.wait_for_timeout(900)
            keep(g, out, "electric-battle")
            g.page.context.close()

            record = (3, 7, 2, 3, 4, ["W", "W", "W", "L", "W", "L", "W", "W", "W"])
            g = rider(browser, url, db, save("Marisol", 32, (22, 8, 5, 3)), [record])
            g.can_talk()
            g.challenge(rematch=True)  # Rematch the Electric Gym leader
            g.player(lambda p: p.get("Battle"), since=0)
            g.can_attack()
            g.page.wait_for_timeout(1100)
            keep(g, out, "gym-rematch")
            g.page.context.close()

            state = save("Marisol", 32, (22, 8, 5, 3), Badges=[True, True, True, True, False, False, False])
            g = rider(browser, url, db, state, [record])
            g.can_talk()
            g.talk()  # Hear the record and rematch requirement
            assert g.offer()["Reason"]
            smoke.button_color(g, g.prompt("OK"), smoke.GOLD, "only OK closes the unavailable rematch")
            g.page.wait_for_timeout(300)
            keep(g, out, "gym-record-summary")
        finally:
            smoke.stop(child)
    print("Wrote", ", ".join(sorted(p.name for p in out.glob("*.png"))))


if __name__ == "__main__":
    main()
