"""Play as guests in real browsers: Play Now, reloads, a server restart, a duel and a trade
between guests, linking Discord from Settings › Account, and a Discord account that
already has a rider.

Run from the repository root after `make`; screenshots are written to build/guest/ (or
GUEST_SHOTS).
"""
import hashlib
import os
import sqlite3
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import sync_playwright

import browser_smoke as smoke
import trade_smoke
from browser_smoke import BUTTON, GOLD, Game, center, free_addr, start, stop
from pvp_smoke import duel, monster

SHOTS = Path(os.environ.get("GUEST_SHOTS", "build/guest"))
SIZES = {"desktop": (1280, 800), "mobile": (390, 844)}


def tag(g):
    return "mobile" if g.mobile else "desktop"


def landing(g, url):
    """The landing page offers Play Now first and Discord second, without loading the game."""
    g.page.goto(url)
    play = g.page.get_by_role("button", name="Play Now")
    discord = g.page.get_by_role("link", name="Sign in with Discord")
    play.wait_for(timeout=10_000)
    assert g.page.locator("canvas").count() == 0, "the game must not load before Play Now"
    fetched = g.page.evaluate("performance.getEntriesByType('resource').map(r => r.name)")
    assert not any(".wasm" in r or "/game." in r or "boot." in r for r in fetched), fetched
    text = g.page.locator("main").inner_text()
    assert "No account needed" in text and "deleted" not in text, text
    a, b = play.bounding_box(), discord.bounding_box()
    height = g.page.viewport_size["height"]
    assert a["y"] + a["height"] <= height and b["y"] + b["height"] <= height, "both buttons are above the fold"
    # Play Now comes first (above on phones, left on desktops) and is the bigger button.
    first = a["y"] < b["y"] or (a["y"] == b["y"] and a["x"] < b["x"])
    assert first and a["width"] * a["height"] > b["width"] * b["height"], (a, b)
    g.page.screenshot(path=SHOTS / f"landing-{tag(g)}.png")
    print(f"landing {tag(g)}: Play Now {a}, Discord {b}")
    return play


def play(g, url):
    """Play Now: the server makes a guest rider and opens the game."""
    landing(g, url).click()
    g.page.locator("canvas").wait_for(timeout=20_000)
    return g.player(lambda p: True)


def session(g, url):
    return g.page.request.get(url + "/auth/session").json()


def player_id(g, db):
    token = next(c["value"] for c in g.page.context.cookies() if c["name"] == "lowtide_session")
    with sqlite3.connect(db) as conn:
        return conn.execute("SELECT player_id FROM sessions WHERE token_hash=?",
                            (hashlib.sha256(bytes.fromhex(token)).digest(),)).fetchone()[0]


def discord_id(db, pid):
    with sqlite3.connect(db) as conn:
        return conn.execute("SELECT discord_id FROM players WHERE id=?", (pid,)).fetchone()[0]


def ready(g):
    smoke.interact_ready(g, trade_smoke.overworld(g)["interact"], "overworld controls enabled")


def account(g, shot=None):
    """Open Settings › Account from the top bar's gear; returns the Account action button."""
    ready(g)
    rep = g.report()
    g.tap(*center(rep["settings"]))
    smoke.button_color(g, rep["settingsRows"]["Account"], BUTTON, "Settings")
    g.tap(*center(rep["settingsRows"]["Account"]))
    smoke.button_color(g, rep["accountAction"], GOLD, "Account action")
    if shot:
        g.page.wait_for_timeout(300)
        g.page.screenshot(path=SHOTS / f"{shot}-{tag(g)}.png")
    return rep["accountAction"]


def link(g, user, shot=None):
    """Link Discord from Settings › Account, approving as user on the fake consent page."""
    button = account(g, shot)
    smoke.DISCORD.user = user
    g.incoming.clear()
    g.tap(*center(button))


def latest(g):
    return next(m["Player"] for m in reversed(g.incoming) if m.get("Player"))


def back_to_game(g):
    g.page.locator("canvas").wait_for(timeout=20_000)
    return g.player(lambda p: True)


def restored(g, url, want, name):
    g.incoming.clear()
    g.launch(url, signed_in=True)
    p = g.player(lambda p: True)
    assert (p["ID"], p["Name"], p["Pos"], p["Party"]) == (want["ID"], want["Name"], want["Pos"], want["Party"]), (name, p, want)
    return p


def guests(browser, url, db):
    """Two phones and a desktop play as guests; the desktop reloads into its rider."""
    a, b, c = Game(browser), Game(browser), Game(browser, mobile=False)
    riders = [play(g, url) for g in (a, b, c)]
    assert len({p["ID"] for p in riders}) == 3 and all(p["Name"].startswith("Rider ") for p in riders), riders
    for g in (a, b, c):
        s = session(g, url)
        assert s["guest"] and not s["discord"], s
    a.starter(0)
    b.starter(1)
    c.starter(2)
    first = a.player(lambda p: p["Party"])
    a.move_until("right", lambda p: p["X"] > first["Pos"]["X"], "guest walks")
    a.page.wait_for_timeout(500)
    pos = next(m["Pos"] for m in reversed(a.incoming) if m.get("Pos"))
    moved = first | {"Pos": {k: pos[k] for k in ("Map", "X", "Y")}}
    restored(a, url, moved, "reload")
    for g in (b, c):
        ready(g)
    want = c.player(lambda p: p["Party"])
    restored(c, url, want, "desktop reload")
    account(c, "account-guest")
    c.page.keyboard.press("Escape")
    c.page.keyboard.press("Escape")
    return a, b, c, moved


def multiplayer(a, b, a_id, b_id, url):
    """The two guests see each other, duel and trade like any riders."""
    won, lost = duel(a, b, b_id)
    assert won["Result"] == 1 and lost["Result"] == -1, (won, lost)
    for g in (a, b):
        g.tap(193, g.h - 28)  # Done
        ready(g)
    a.page.wait_for_timeout(7200)  # The invite cooldown after the duel's invitation.
    since = [len(a.incoming), len(b.incoming)]
    trade_smoke.invite(a, b, b_id)
    trade_smoke.answer(b, 0)
    trade_smoke.view(a, lambda t: t["Initiator"], "A's trade", since[0])
    mine = trade_smoke.pick(a, 0, 0, since[0])["Mine"]
    trade_smoke.view(b, lambda t: t.get("Theirs"), "A's offer reaches B", since[1])
    b.page.wait_for_timeout(300)
    b.tap(*center(b.report()["trade"]["offer"]))
    theirs = trade_smoke.pick(b, 1, 0, since[1])["Mine"]
    trade_smoke.view(a, lambda t: t.get("Theirs") and t.get("Mine"), "both offers", since[0])
    trade_smoke.confirm(a, since[0])
    trade_smoke.view(b, lambda t: t.get("Confirmed") and t["Confirmed"][1], "A's confirmation", since[1])
    trade_smoke.confirm(b, since[1])
    for g, s in ((a, since[0]), (b, since[1])):
        g.message(lambda m: "Traded" in ((m.get("Result") or {}).get("Text") or ""), "trade notice", since=s)
        ready(g)
    return mine, theirs


def species(save):
    return sorted(m["Species"] for m in save["Party"] + (save.get("Storage") or []))


def main():
    Path("build").mkdir(exist_ok=True)
    SHOTS.mkdir(parents=True, exist_ok=True)
    smoke.DISCORD = smoke.FakeDiscord()
    with TemporaryDirectory() as tmp, sync_playwright() as pw:
        db = Path(tmp) / "game.db"
        addr = free_addr()
        child, url = start(db, addr)
        try:
            browser = pw.chromium.launch()
            a, b, c, moved = guests(browser, url, db)
            a_id, b_id = player_id(a, db), player_id(b, db)
        finally:
            stop(child)

        # While the server is down, give the guests teams for a predictable duel and a trade.
        # A walked right from the start; B waits on the tile just behind, beside A.
        saved = smoke.export_save(db, a_id)
        assert saved["Pos"] == moved["Pos"], "the guest's position was saved before the restart"
        smoke.import_save(db, a_id, saved | {"Party": [monster(1, 9, 2, 1), monster(2, 8, 30, 159, 654)], "NextID": 10})
        saved = smoke.export_save(db, b_id)
        beside = moved["Pos"] | {"X": moved["Pos"]["X"] - 1}
        smoke.import_save(db, b_id, saved | {"Pos": beside, "Dir": 3, "Party": [monster(1, 2, 49, 1, 917)], "Storage": [monster(3, 27, 12, 40)], "NextID": 10})

        child, _ = start(db, addr)
        try:
            for g in (a, b):
                g.incoming.clear()
                g.launch(url, signed_in=True)
            p = a.player(lambda p: True)
            assert p["ID"] == a_id and p["Pos"] == moved["Pos"] and p["Name"] == moved["Name"], p
            gave, got = multiplayer(a, b, a_id, b_id, url)
            ana, ryan = smoke.export_save(db, a_id), smoke.export_save(db, b_id)
            assert got["Species"] in species(ana) and gave["Species"] in species(ryan), (ana, ryan)
            with sqlite3.connect(db) as conn:
                duels = conn.execute("SELECT COUNT(*) FROM duel_sides WHERE player_id IN (?, ?)", (a_id, b_id)).fetchone()[0]
            assert duels == 2, duels

            # A links Discord from Account; the rider, its duel and its trade stay put.
            before = latest(a)
            ana_user = smoke.discord_user(201)
            link(a, ana_user, "account-link")
            p = back_to_game(a)
            assert (p["ID"], p["Name"], p["Pos"], p["Party"]) == (before["ID"], before["Name"], before["Pos"], before["Party"]), (p, before)
            s = session(a, url)
            assert not s["guest"] and s["discord"].startswith(ana_user["global_name"]), s
            assert discord_id(db, a_id) == ana_user["id"] and player_id(a, db) == a_id
            assert smoke.export_save(db, a_id) == ana
            account(a, "account-linked")
            assert not a.errors, a.errors

            # A Discord rider signs in as before, on a desktop.
            d = Game(browser, mobile=False)
            d.launch(url)
            d.starter(1)
            d_id = player_id(d, db)
            d_save = smoke.export_save(db, d_id)
            assert discord_id(db, d_id) == d.user["id"]

            # B tries to link that account: the server asks, at both sizes, and changes nothing.
            link(b, d.user)
            b.page.get_by_role("button", name="Keep playing as guest").wait_for(timeout=10_000)
            text = b.page.locator("main").inner_text()
            assert "Rider" in text and d.user["global_name"] in text and "never merges" in text, text
            for size, (w, h) in SIZES.items():
                b.page.set_viewport_size({"width": w, "height": h})
                b.page.screenshot(path=SHOTS / f"conflict-{size}.png")
            b.page.set_viewport_size({"width": 390, "height": 844})
            assert discord_id(db, b_id) is None and smoke.export_save(db, d_id) == d_save
            b.page.get_by_role("button", name="Keep playing as guest").click()
            p = back_to_game(b)
            assert p["ID"] == b_id and session(b, url)["guest"], p

            # Choosing the Discord account opens its rider; the guest stays as it was.
            link(b, d.user)
            b.page.get_by_role("button", name="Continue with my Discord rider").click()
            p = back_to_game(b)
            assert p["ID"] == d_id and player_id(b, db) == d_id, p
            assert discord_id(db, b_id) is None and smoke.export_save(db, b_id) == ryan
            assert not b.errors and not c.errors and not d.errors, (b.errors, c.errors, d.errors)
        finally:
            stop(child)
    print("Passed: Play Now at phone and desktop sizes, reload and restart restore guests, guests duel and trade, "
          "linking Discord keeps the rider, and a Discord account with a rider asks before switching.")


if __name__ == "__main__":
    main()
