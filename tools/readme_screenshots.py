"""Capture the README logo from the compiled game, or curate guide smoke captures.

Runs the real server on a temporary database with the test-only fake Discord, seeds a
mid-game save, and drives the real WASM client in Chromium at a phone-shaped viewport.
The 480x1041 viewport at a device pixel ratio of 4/3 draws the map's artwork 1:1, so no map
pixel is resampled.

Usage: python3 tools/readme_screenshots.py [--guide | --landing] [OUTPUT_DIR]
       (default docs/screenshots; --guide uses fresh browser, appearance, travel, PvP, trade, layout, emblem, challenge, switch and tonic smokes;
       --landing captures the sign-in page's battle screenshot at 1280x800 on a desktop)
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
    "bag-use": "tonic-use-cordial-390x844",
    "wild-battle": "wild-mobile",
    "battle-text": "battle-dialogue-waiting-for-continue",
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
    "trade-invite": "trade-invite-390x844",
    "trade-pick": "trade-pick-390x844",
    "trade-confirm": "trade-confirm-844x390",
    "streak": "layout-streak-390x844",
    "player-travel": "travel-online-landscape",
}
MOVE_PP = [int(pp) for pp in re.findall(r'^\s*\{"[^"]+", \w+, \d+, \d+, (\d+),', (ROOT / "internal/game/content.go").read_text(), re.M)]
BASE_HP = {0: 28, 1: 30, 2: 31} | {s[0]: s[4][0] for s in json.loads((ROOT / "internal/game/roster.json").read_text())}


ROSTER = {s[0]: s for s in json.loads((ROOT / "internal/game/roster.json").read_text())}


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
    cream = Image.new("RGB", bar.size, (248, 227, 194))
    mask = ImageChops.difference(bar, cream).convert("L").point(lambda v: 255 * (v == 0))
    found = mask.getbbox()
    if found is not None:
        # The wordmark is the first run of cream columns; letters are a pixel apart, and the
        # streak count and other cream text come after a wider gap.
        cols = [x for x in range(found[0], found[2]) if mask.crop((x, 0, x + 1, mask.height)).getbbox()]
        end = next((a for a, b in zip(cols, cols[1:]) if b - a > 3 * k), cols[-1]) + 1
        found = mask.crop((0, 0, end, mask.height)).getbbox()
    if found is None:
        # Narrow portrait top bars leave the wordmark out; keep the logo already cut.
        assert (out / "logo.png").exists(), "no wordmark to cut the logo from"
        return
    # Sample the middle of each interface pixel to undo the canvas's scale.
    left, top = int(found[0] / k), int(found[1] / k)
    # One more pixel right and down keeps the wordmark's drop shadow.
    right, bottom = math.ceil(found[2] / k) + 1, math.ceil(found[3] / k) + 1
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
    g.can_interact()
    g.page.wait_for_timeout(500)
    keep(g, out, "guide-intersection")
    g.page.context.close()

    state = save("Marisol", 32, (0, 10, 11, 2))
    state["Party"][0]["Origin"] = {"Kind": 3}  # Chosen in Del Mar, map 0.
    g = rider(browser, url, db, state)
    g.can_interact()
    g.tap(*smoke.center(g.report()["party"]))
    g.color(9, 32, smoke.PLATE, "Party panel")
    g.tap(*smoke.center(g.report()["roster"]["party"]["cards"][0]))  # The lead's profile.
    smoke.wait(g.page, lambda: json.loads(g.page.evaluate("lowtidePanel()"))["Panel"] == "monster", "lead's profile")
    g.page.wait_for_timeout(300)
    keep(g, out, "guide-monster-profile")
    g.page.keyboard.press("Escape")  # Back to Party with the lead still selected, showing its XP.
    smoke.wait(g.page, lambda: json.loads(g.page.evaluate("lowtidePanel()"))["Panel"] == "party", "back to Party")
    g.page.set_viewport_size({"width": 844, "height": 390})
    lead = g.report()["roster"]["party"]["cards"][0]
    g.color(lead["Min"]["X"] + 4, lead["Min"]["Y"] + 4, smoke.GOLD, "selected lead in landscape")
    keep(g, out, "guide-party")
    g.page.context.close()
    print(f"Wrote {len(GUIDE_SHOTS) + 3} guide screenshots to {out}")


def frame(g, out, name):
    """Save the desktop game frame below its title bar, without the page margin around it."""
    img = Image.open(io.BytesIO(g.page.screenshot())).convert("RGB")
    bg = img.getpixel((2, 2))
    def bands(n, line):
        """Runs of rows or columns that are all page background, as (start, end) pairs."""
        runs = []
        for i in range(n):
            if all(p == bg for p in line(i)):
                if runs and runs[-1][1] == i - 1:
                    runs[-1][1] = i
                else:
                    runs.append([i, i])
        return runs
    rows = bands(img.height, lambda y: (img.getpixel((x, y)) for x in range(0, img.width, 2)))
    # The title bar sits between the top margin and the first gap below it.
    top = next(r[1] + 1 for r in rows if r[0] > 0)
    bottom = next((r[0] for r in rows if r[0] > top), img.height)
    cols = bands(img.width, lambda x: (img.getpixel((x, y)) for y in range(top, bottom, 2)))
    left = cols[0][1] + 1 if cols[0][0] == 0 else 0
    right = cols[-1][0] if cols[-1][1] == img.width - 1 else img.width
    img.crop((left, top, right, bottom)).save(out / f"{name}.png", optimize=True)
    assert not g.errors, g.errors


def landing(browser, url, db, out):
    """A wild battle on the beach for the sign-in page, captured from the 1280x800 desktop
    layout. tools/trailer.py records the page's trailer."""
    def desktop(state):
        g = smoke.Game(browser, mobile=False)
        seed(g, url, db, state)
        g.launch(url, signed_in=True)
        return g

    ally, foe = 78, 12  # Merrit, a Normal picnic-raiding raccoon, meets Crimp, a Water fiddler crab.
    wild = {"ID": 0, "Species": foe, "Level": 16, "HP": (BASE_HP[foe] + 4 * 16) * 2 // 3, "PP": [20] * 4}
    title = "Wild " + ROSTER[foe][1]
    state = save("Marisol", 32, (14, 14, 10, 0), Battle={"Wild": True, "Title": title, "Foes": [wild], "Log": [title + " appeared!"]})
    state["Party"][0] = monster(1, ally, 18, ROSTER[ally][5][1:5])
    g = desktop(state)
    g.read_on("battle introduction")
    g.page.wait_for_timeout(1500)
    frame(g, out, "landing-battle")
    g.page.context.close()
    print(f"Wrote landing-battle.png to {out}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--guide", action="store_true", help="optimize guide captures previously produced by the smokes")
    parser.add_argument("--landing", action="store_true", help="capture the sign-in page's battle screenshot")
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
            if args.landing:
                landing(browser, url, db, out)
                return

            g = rider(browser, url, db, save("Marisol", 32, (2, 20, 12, 3)))
            g.can_interact()
            g.page.wait_for_timeout(500)
            keep(g, out, "key-largo")
            logo(out)
            g.page.context.close()
        finally:
            smoke.stop(child)
    print("Wrote", ", ".join(sorted(p.name for p in out.glob("*.png"))))


if __name__ == "__main__":
    main()
