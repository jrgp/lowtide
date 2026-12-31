"""Capture representative overworld screenshots from the compiled game, drawing its artwork 1:1.

Usage: python3 tools/screenshots.py [--size=WxH@SCALE] OUTPUT_DIR [PREFIX]

--size takes another viewport and device pixel ratio, such as --size=844x390@3 for a phone held
sideways or --size=1280x800@1 for a desktop. Viewports 1024 or more pixels wide are captured as a
desktop browser, without touch.
"""
import hashlib
import sqlite3
import sys
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import sync_playwright

import browser_smoke as smoke

# At 4/3 device pixels per CSS pixel, the canvas is 640 pixels wide: the 240-pixel-wide interface
# at 8/3 and the map's 32 px artwork at exactly 1:1. The extra CSS row keeps the height from
# limiting the scale.
VIEWPORT = {"width": 480, "height": 1041}
SCALE = 4 / 3

# Name, map, x, y, facing (0 down, 1 left, 2 right, 3 up).
PLACES = [
    ("del-mar", 0, 14, 11, 0),
    ("del-mar-beach", 0, 14, 18, 0),
    ("sunline", 1, 17, 12, 3),
    ("key-largo", 2, 14, 10, 0),
    ("key-largo-shore", 2, 7, 15, 0),
    ("sawgrass", 3, 9, 8, 1),
    ("palmetto", 4, 14, 12, 3),
    ("red-grade", 5, 17, 12, 3),
    ("mesa-vista", 6, 14, 12, 3),
    ("water-gym", 7, 8, 12, 3),
    ("grass-gym", 8, 8, 12, 3),
    ("fire-gym", 9, 8, 12, 3),
    ("carmel", 10, 16, 12, 3),
    ("sierra-vista", 11, 15, 12, 3),
    ("st-augustine", 12, 16, 12, 3),
    ("tahoe", 13, 14, 11, 0),
    ("overseas-road", 14, 16, 11, 0),
    ("orange-grove", 15, 12, 16, 0),
    ("mission-road", 16, 16, 10, 3),
    ("ridge-trail", 17, 12, 18, 0),
    ("cypress-trail", 18, 14, 12, 0),
    ("old-spanish-trail", 19, 11, 13, 2),
    ("alpine-pass", 20, 14, 14, 0),
    ("lantern-cove", 21, 11, 2, 0),
    ("electric-gym", 22, 8, 10, 3),
    ("flying-gym", 23, 8, 10, 3),
    ("poison-gym", 24, 8, 10, 3),
    ("ice-gym", 25, 8, 10, 3),
    ("fort-interior", 26, 8, 6, 0),
    ("ski-lodge-interior", 27, 8, 6, 0),
    # Town clinics and shops, at or a step back from the counter.
    ("del-mar-clinic", 28, 5, 4, 3),
    ("del-mar-shop", 29, 4, 4, 3),
    ("key-largo-clinic", 30, 6, 4, 3),
    ("key-largo-shop", 31, 3, 4, 3),
    ("palmetto-clinic", 32, 5, 4, 3),
    ("palmetto-shop", 33, 6, 4, 3),
    ("mesa-vista-clinic", 34, 5, 4, 3),
    ("mesa-vista-shop", 35, 3, 4, 3),
    ("carmel-clinic", 36, 5, 4, 3),
    ("carmel-shop", 37, 5, 4, 3),
    ("sierra-vista-clinic", 38, 3, 4, 3),
    ("sierra-vista-shop", 39, 5, 4, 3),
    ("st-augustine-clinic", 40, 5, 3, 3),
    ("st-augustine-shop", 41, 5, 3, 3),
    ("tahoe-clinic", 42, 5, 4, 3),
    ("tahoe-shop", 43, 3, 4, 3),
]


def place(game, url, db, where):
    ctx = game.page.context
    smoke.DISCORD.user = game.user
    response = ctx.request.get(url + "/auth/discord/login")
    # The server allows a burst of ten sign-ins, then one every three seconds.
    for _ in range(5):
        if response.status != 429:
            break
        game.page.wait_for_timeout(3000)
        response = ctx.request.get(url + "/auth/discord/login")
    assert response.ok, response.url
    token = next(c["value"] for c in ctx.cookies() if c["name"] == "lowtide_session")
    digest = hashlib.sha256(bytes.fromhex(token)).digest()
    _, m, x, y, facing = where
    save = {"Party": [{"ID": 1, "Species": 0, "Level": 5, "XP": 125, "HP": 48, "PP": [25, 16, 0, 0]}],
            "NextID": 2, "Bag": [5, 0, 3], "Money": 140, "Pos": {"Map": m, "X": x, "Y": y}, "Dir": facing}
    with sqlite3.connect(db) as conn:
        player_id = conn.execute("SELECT player_id FROM sessions WHERE token_hash=?", (digest,)).fetchone()[0]
    smoke.import_save(db, player_id, save)


def main():
    viewport, scale = VIEWPORT, SCALE
    args = []
    for a in sys.argv[1:]:
        if a.startswith("--size="):
            size, _, dpr = a.removeprefix("--size=").partition("@")
            w, h = size.split("x")
            viewport, scale = {"width": int(w), "height": int(h)}, float(dpr or 1)
        else:
            args.append(a)
    out = Path(args[0])
    prefix = args[1] if len(args) > 1 else ""
    out.mkdir(parents=True, exist_ok=True)
    smoke.DISCORD = smoke.FakeDiscord()
    with TemporaryDirectory() as tmp, sync_playwright() as pw:
        db = Path(tmp) / "game.db"
        child, url = smoke.start(db, smoke.free_addr())
        try:
            browser = pw.chromium.launch()
            for where in PLACES:
                g = smoke.Game(browser, mobile=viewport["width"] < 1024, scale=scale)
                g.page.set_viewport_size(viewport)
                place(g, url, db, where)
                g.launch(url, signed_in=True)
                if viewport == VIEWPORT:
                    g.can_interact()
                    g.page.wait_for_timeout(900)
                else:
                    g.page.wait_for_timeout(2500)
                g.page.screenshot(path=str(out / f"{prefix}{where[0]}.png"))
                assert not g.errors, g.errors
                g.page.context.close()
        finally:
            smoke.stop(child)


if __name__ == "__main__":
    main()
