"""Resize one running game through phone, tablet and desktop viewports and tap its controls.

The page is never reloaded: each size, and each turn between portrait and landscape, must
relayout the canvas live. Controls are tapped where tools/layoutreport says the client draws
them, so the test fails if what is drawn and what is clickable drift apart.
"""
import hashlib
import sqlite3
from datetime import datetime, timedelta, timezone
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import sync_playwright

import browser_smoke as smoke
from browser_smoke import button_color, center

# Phones, tablets and desktops, turned back and forth between portrait and landscape.
VIEWPORTS = [(390, 844), (844, 390), (768, 1024), (1024, 768), (1280, 800), (1280, 720), (1920, 1080), (2560, 1080),
             (800, 800), (1180, 820), (600, 900), (3840, 1080), (360, 1000), (390, 844), (844, 390)]
# A desktop browser window resized and turned, including to phone shapes.
DESKTOP = [(1280, 800), (1920, 1080), (2560, 1080), (844, 390), (390, 844), (1366, 768)]
ACT_MOVE, ACT_TALK, ACT_SWITCH, ACT_BUY = 1, 3, 5, 8
EMBER = (231, 138, 108)
PAPER = (248, 227, 194)


def monster(i, species, moves):
    return {"ID": i, "Species": species, "Level": 50, "XP": 0, "HP": 200, "PP": [25, 0, 0, 0],
            "Learned": [m + 1 for m in moves] + [0] * (4 - len(moves))}


def save(**extra):
    party = [monster(i + 1, s, [0]) for i, s in enumerate([45, 49, 25, 36, 45, 49])]
    return {"Name": "Marisol", "Appearance": 32, "Party": party, "NextID": 8, "Bag": [3, 3, 3], "Money": 100,
            "Pos": {"Map": 3, "X": 9, "Y": 8}, "Dir": 1, "Visits": 0b11111} | extra


def flame(r):
    """A point in the lit streak flame's ember body: its 11 px tall icon sits 2 px in,
    centered on the bar (see streakHUD)."""
    return r["Min"]["X"] + 4, r["Min"]["Y"] + (r["Max"]["Y"] - r["Min"]["Y"] - 11) // 2 + 5


def rider(browser, url, db, state, streak=False, mobile=True):
    g = smoke.Game(browser, mobile=mobile)
    smoke.DISCORD.user = g.user
    assert g.page.context.request.get(url + "/auth/discord/login").ok
    token = next(c["value"] for c in g.page.context.cookies() if c["name"] == "lowtide_session")
    with sqlite3.connect(db) as conn:
        pid = conn.execute("SELECT player_id FROM sessions WHERE token_hash=?",
                           (hashlib.sha256(bytes.fromhex(token)).digest(),)).fetchone()[0]
    smoke.import_save(db, pid, state)
    if streak:
        yesterday = (datetime.now(timezone.utc).date() - timedelta(days=1)).isoformat()
        with sqlite3.connect(db) as conn:
            conn.execute("INSERT INTO player_streaks VALUES (?, 3, 5, ?)", (pid, yesterday))
    g.launch(url, signed_in=True)
    return g


def resize(g, w, h):
    g.page.set_viewport_size({"width": w, "height": h})
    g.page.wait_for_timeout(400)
    box = g.page.locator("canvas").bounding_box()
    assert (round(box["width"]), round(box["height"])) == (w, h), f"canvas did not follow the {w}x{h} viewport: {box}"
    scroll = g.page.evaluate("[document.documentElement.scrollWidth, document.documentElement.scrollHeight]")
    assert scroll == [w, h], f"the page scrolls at {w}x{h}: {scroll}"


def fills(g, w, h):
    """The UI, scaled the same both ways, covers the canvas to within a UI pixel at every shape,
    so no bars are left beside it, and nothing at the canvas's edges is black."""
    lw, lh, s, _, _ = g.layout()
    assert w - lw * s <= s + 1 and h - lh * s <= s + 1, f"bars beside the {lw}x{lh} UI at {w}x{h} (scale {s})"
    img = g.shot()
    k = img.width / w
    edge = [img.getpixel((round(x * k), round(y * k)))[:3] for x, y in [(0, 0), (w - 1, 0), (0, h - 1), (w - 1, h - 1), (0, h // 2), (w - 1, h // 2)]]
    assert all(sum(p) > 30 for p in edge), f"black at the canvas's edge at {w}x{h}: {edge}"


def sent(g, op, since, name, arg=None):
    smoke.wait(g.page, lambda: any(i[0] == op and arg in (None, i[1]) for i in g.outgoing[since:]), name)


def crossed(g, r):
    """Whether the button at r shows the muted speaker's ember cross."""
    img = g.shot()
    k = img.width // g.page.viewport_size["width"]
    x0, y0 = g.xy(r["Min"]["X"], r["Min"]["Y"])
    x1, y1 = g.xy(r["Max"]["X"], r["Max"]["Y"])
    return EMBER in {c for _, c in img.crop((x0 * k, y0 * k, x1 * k, y1 * k)).getcolors(1 << 16)}


def overworld(browser, url, db, layouts):
    """Step left and right with the D-pad at every size."""
    # Del Mar's walkway, not the route's brush, so a random encounter can't interrupt the steps.
    g = rider(browser, url, db, save(Pos={"Map": 0, "X": 6, "Y": 12}), streak=True)
    g.page.wait_for_timeout(1200)
    for n, (w, h) in enumerate(VIEWPORTS):
        resize(g, w, h)
        l = layouts[f"{w}x{h}"]
        fills(g, w, h)
        g.page.screenshot(path=f"build/layout-overworld-{w}x{h}.png")
        arrow = l["arrows"][1 + n % 2]  # left, then right, so the rider stays put
        before = len(g.outgoing)
        g.tap(*center(arrow))
        sent(g, ACT_MOVE, before, f"D-pad step at {w}x{h}")
        g.page.wait_for_timeout(300)
        if n == 0:
            smoke.wait(g.page, lambda: any(
                (m.get("Streak") or {}).get("SnareAwarded") and (m.get("Streak") or {}).get("XPActivated")
                for m in g.incoming), "first step activates both daily rewards")
        if n in (0, 1):
            g.tap(*center(l["streak"]))
            close = l["streakClose"]
            g.color(close["Min"]["X"] + 4, close["Min"]["Y"] + 4, smoke.GOLD, f"streak details at {w}x{h}")
            g.page.screenshot(path=f"build/layout-streak-{w}x{h}.png")
            g.tap(*center(close))
            # The gear opens Settings, whose Account goes back to Settings, then the overworld.
            g.tap(*center(l["settings"]))
            menu = l["menu"]
            g.color(menu["Min"]["X"] + 4, menu["Max"]["Y"] - 4, smoke.PLATE, f"gear opens Settings at {w}x{h}")
            for row in l["settingsRows"].values():
                button_color(g, row, smoke.BUTTON, f"Settings row at {w}x{h}")
            g.tap(*center(l["settingsRows"]["Account"]))
            button_color(g, l["accountCredits"], smoke.BUTTON, f"Account at {w}x{h}")
            g.page.keyboard.press("Escape")
            button_color(g, l["settingsRows"]["Account"], smoke.BUTTON, f"Account goes back to Settings at {w}x{h}")
            g.page.keyboard.press("Escape")
            smoke.interact_ready(g, l["interact"], f"overworld after Settings at {w}x{h}")
            # The online count opens the directory without losing the streak badge.
            online = l["onlineTop"]
            g.tap(online["X"], online["Y"])
            smoke.wait(g.page, lambda: any(m.get("Riders") for m in g.incoming), f"online list at {w}x{h}")
            g.page.wait_for_timeout(300)
            g.color(*flame(l["streak"]), EMBER, f"streak badge stays with the online list at {w}x{h}")
            g.page.keyboard.press("Escape")
            smoke.interact_ready(g, l["interact"], f"overworld after the online list at {w}x{h}")
            g.color(*flame(l["streak"]), EMBER, f"streak badge after the online list at {w}x{h}")
        # The speaker icon shows a red cross while muted.
        sound = l["sound"]
        g.tap(*center(sound))
        smoke.wait(g.page, lambda: crossed(g, sound), f"muted speaker at {w}x{h}")
        g.tap(*center(sound))
        smoke.wait(g.page, lambda: not crossed(g, sound), f"unmuted speaker at {w}x{h}")
    assert not g.errors, g.errors
    g.page.context.close()


def stepped(g, op_dir, since, name, key=None):
    """Hold a key, or wait for a held control, until the rider has stepped."""
    before = len(g.outgoing)
    if key:
        g.page.keyboard.down(key)
    try:
        sent(g, ACT_MOVE, before, name, arg=op_dir)
        g.message(lambda m: m.get("Pos"), f"{name} moves the rider", since=since)
    finally:
        if key:
            g.page.keyboard.up(key)
    g.page.wait_for_timeout(300)


def saved_controls(g):
    return g.page.evaluate("localStorage.getItem('lowtide-controls')")


def compact_controls(browser, url, db, layouts):
    """A desktop starts with the D-pad hidden behind a toolbar, which keeps every overworld
    action; the D-pad can be shown and hidden again, and the choice survives a reload."""
    g = rider(browser, url, db, save(Pos={"Map": 0, "X": 6, "Y": 12}), mobile=False)
    g.page.wait_for_timeout(1200)
    assert saved_controls(g) is None
    for n, (w, h) in enumerate(DESKTOP):
        resize(g, w, h)
        l = layouts[f"{w}x{h}"]
        bar = l["compact"]
        smoke.interact_ready(g, bar["interact"], f"compact toolbar at {w}x{h}")
        assert not g.interact_drawn(l["interact"]), f"no D-pad layout at {w}x{h}"
        assert g.pixel(1, 1) != PAPER, f"no stray D-pad arrows in the corner at {w}x{h}"
        g.page.screenshot(path=f"build/layout-compact-{w}x{h}.png")
        since = len(g.incoming)
        stepped(g, 1 + n % 2, since, f"keyboard step with the D-pad hidden at {w}x{h}", key=("ArrowLeft", "ArrowRight")[n % 2])
    l = layouts["1280x800"]
    bar = l["compact"]
    resize(g, 1280, 800)
    # Menu and Party open from the toolbar; Escape returns to it.
    for name in ("menuButton", "party"):
        g.tap(*center(bar[name]))
        menu = l["menu"]
        g.color(menu["Min"]["X"] + 4, menu["Max"]["Y"] - 4, smoke.PLATE, f"toolbar {name} opens its menu")
        g.page.keyboard.press("Escape")
        smoke.interact_ready(g, bar["interact"], f"back to the toolbar from {name}")
    g.tap(*center(bar["toggle"]))
    smoke.interact_ready(g, l["interact"], "the D-pad shows again")
    assert saved_controls(g) == "dpad"
    since = len(g.incoming)
    g.page.mouse.move(*g.xy(*center(l["arrows"][2])))
    g.page.mouse.down()
    try:
        stepped(g, 2, since, "D-pad click on a desktop")
    finally:
        g.page.mouse.up()
    g.page.reload()
    g.page.locator("canvas").wait_for(timeout=20_000)
    g.message(lambda m: m.get("Player") is not None, "rider after reload", since=len(g.incoming))
    smoke.interact_ready(g, l["interact"], "the shown D-pad survives a reload")
    since = len(g.incoming)
    stepped(g, 1, since, "keyboard step with the D-pad shown", key="a")
    g.tap(*center(l["toggle"]))
    smoke.interact_ready(g, bar["interact"], "the D-pad hides again")
    assert saved_controls(g) == "compact"
    g.page.reload()
    g.page.locator("canvas").wait_for(timeout=20_000)
    smoke.interact_ready(g, bar["interact"], "the hidden D-pad survives a reload")
    assert not g.errors, g.errors
    g.page.context.close()

    # A desktop without a saved choice shows the D-pad as soon as its touchscreen is used.
    g = rider(browser, url, db, save(Pos={"Map": 0, "X": 6, "Y": 12}), mobile=False)
    g.page.wait_for_timeout(1200)
    smoke.interact_ready(g, bar["interact"], "a fresh desktop starts compact")
    since = len(g.incoming)
    stepped(g, 2, since, "keyboard before touching", key="ArrowRight")
    g.cdp.send("Emulation.setTouchEmulationEnabled", {"enabled": True, "maxTouchPoints": 5})
    g.down(*center(l["compact"]["scene"]))
    g.up()
    smoke.interact_ready(g, l["interact"], "touch shows the D-pad")
    assert saved_controls(g) is None, "showing the D-pad for touch isn't a saved choice"
    since = len(g.incoming)
    g.down(*center(l["arrows"][1]))
    try:
        stepped(g, 1, since, "touch D-pad after the keyboard")
    finally:
        g.up()
    since = len(g.incoming)
    stepped(g, 2, since, "keyboard after touching", key="ArrowRight")
    assert not g.errors, g.errors
    g.page.context.close()

    # Touch-first devices start with the D-pad, and can hide it too.
    g = rider(browser, url, db, save(Pos={"Map": 0, "X": 6, "Y": 12}))
    g.page.wait_for_timeout(1200)
    l = layouts["390x844"]
    smoke.interact_ready(g, l["interact"], "a phone starts with the D-pad")
    g.tap(*center(l["toggle"]))
    bar = l["compact"]
    smoke.interact_ready(g, bar["interact"], "the phone's D-pad hides")
    assert saved_controls(g) == "compact"
    g.down(*center(bar["scene"]))
    g.up()
    g.page.wait_for_timeout(200)
    smoke.interact_ready(g, bar["interact"], "a chosen hidden D-pad stays hidden on touch")
    g.page.screenshot(path="build/layout-compact-touch-390x844.png")
    since = len(g.incoming)
    stepped(g, 2, since, "keyboard on a phone with the D-pad hidden", key="d")
    g.tap(*center(bar["toggle"]))
    smoke.interact_ready(g, l["interact"], "the phone's D-pad shows again")
    assert saved_controls(g) == "dpad"
    assert not g.errors, g.errors
    g.page.context.close()


def battle(browser, url, db, layouts):
    """Open the party with the Swap tab and send in a different monster at every size."""
    foe = {"ID": 0, "Species": 49, "Level": 2, "HP": 12, "PP": [25, 0, 0, 0]}
    fight = {"Wild": False, "Title": "Trainer Dale", "Trainer": 0, "Prize": 65, "Foes": [foe],
             "Log": ["Trainer Dale wants to battle!"]}
    g = rider(browser, url, db, save(Battle=fight))
    g.page.wait_for_timeout(1500)
    for n, (w, h) in enumerate(VIEWPORTS):
        resize(g, w, h)
        l = layouts[f"{w}x{h}"]
        g.page.screenshot(path=f"build/layout-battle-moves-{w}x{h}.png")
        slot = 1 + n % 5
        since, before = len(g.incoming), len(g.outgoing)
        # Let the previous turn finish first, or the card's tap could land on a move.
        m = l["moves"][0]["Min"]
        g.read_until(lambda: g.pixel(m["X"] + 4, m["Y"] + 4) == smoke.GOLD, f"battle menu at {w}x{h}")
        for _ in range(20):  # The previous turn's animation must finish before the menu answers.
            g.tap(*center(l["tabs"]["Swap"]))
            g.page.wait_for_timeout(200)
            g.tap(*center(l["switch"][slot]))
            g.page.wait_for_timeout(200)
            if any(i[0] == ACT_SWITCH for i in g.outgoing[before:]):
                break
        sent(g, ACT_SWITCH, before, f"switch at {w}x{h}", arg=slot + 1)
        g.player(lambda p: p["Battle"] and p["Battle"]["Active"] == slot, since=since)
        g.page.screenshot(path=f"build/layout-battle-switch-{w}x{h}.png")
    assert not g.errors, g.errors
    g.page.context.close()


def shop(browser, url, db, layouts):
    g = smoke.Game(browser)
    smoke.seed(g, url, db, "shop")
    g.launch(url, signed_in=True)
    g.can_interact()
    g.interact()
    g.message(lambda m: m.get("Result", {}).get("Panel") == "shop", "shop opened")
    for w, h in VIEWPORTS:
        resize(g, w, h)
        for item, buy in enumerate(layouts[f"{w}x{h}"]["shopBuy"]):
            if item >= 3:
                button_color(g, buy, smoke.DISABLED, f"the ${(500, 1000)[item - 3]} item {item} is unaffordable at {w}x{h}")
            else:
                button_color(g, buy, smoke.GOLD, f"item {item} is affordable at {w}x{h}")
        g.shot(f"layout-shop-{w}x{h}")
    for (w, h), item, cash, bag in [
        ((844, 390), 1, 70, [5, 1, 3, 0, 0]),
        ((1280, 800), 2, 45, [5, 1, 4, 0, 0]),
        ((2560, 1080), 0, 15, [6, 1, 4, 0, 0]),
    ]:
        resize(g, w, h)
        buy = layouts[f"{w}x{h}"]["shopBuy"][item]
        before, since = len(g.outgoing), len(g.incoming)
        g.tap(*center(buy))
        sent(g, ACT_BUY, before, f"buy item {item} at {w}x{h}", arg=item)
        g.player(lambda p: p["Money"] == cash and p["Bag"] == bag, since=since)
    for buy in layouts["2560x1080"]["shopBuy"]:
        button_color(g, buy, smoke.DISABLED, "unaffordable after buying")
    assert not g.errors, g.errors
    g.page.context.close()

    g = smoke.Game(browser)
    smoke.seed(g, url, db, "shop-full")
    g.launch(url, signed_in=True)
    g.can_interact()
    g.interact()
    g.message(lambda m: m.get("Result", {}).get("Panel") == "shop", "shop opened with a full slot")
    buys = layouts["390x844"]["shopBuy"]
    before = len(g.outgoing)
    for buy, label in zip(buys, ("full Snare slot", "unaffordable Grip Snare")):
        button_color(g, buy, smoke.DISABLED, label)
        g.tap(*center(buy))
    button_color(g, buys[2], smoke.GOLD, "affordable Tonic has room")
    assert not any(i[0] == ACT_BUY for i in g.outgoing[before:]), "a disabled button sent a purchase"
    g.tap(*center(buys[2]))
    g.player(lambda p: p["Money"] == 5 and p["Bag"] == [99, 0, 4, 0, 0])
    assert not g.errors, g.errors
    g.page.context.close()


def interact(browser, url, db, layouts):
    """Interact is dimmed and sends nothing with nobody in reach, and lights up facing the clerk.
    The D-pad's arms steer from the free space around the cross too."""
    l = layouts["390x844"]
    below = dict(smoke.DEL_MAR_SHOP_COUNTER, Y=smoke.DEL_MAR_SHOP_COUNTER["Y"] + 1)
    g = rider(browser, url, db, save(Pos=below, Dir=0))
    smoke.wait(g.page, lambda: (lambda c: c["Working"] and not c["Interact"])(g.controls()), "nothing in reach of the aisle")
    button_color(g, l["interact"], smoke.DISABLED, "Interact dimmed in the aisle")
    g.page.screenshot(path="build/layout-interact-disabled-390x844.png")
    before = len(g.outgoing)
    g.tap(*center(l["interact"]))
    g.page.keyboard.press("e")
    g.page.wait_for_timeout(500)
    assert not any(i[0] == ACT_TALK for i in g.outgoing[before:]), "a dimmed Interact sent an Interact"
    # Step up to the counter by holding the D-pad's up target above the drawn arm.
    up = l["padTargets"][3]
    assert up["Min"]["Y"] < l["arrows"][3]["Min"]["Y"], "up's target reaches above the arm"
    since, before = len(g.incoming), len(g.outgoing)
    g.down((up["Min"]["X"] + up["Max"]["X"]) // 2, up["Min"]["Y"] + 1)
    try:
        sent(g, ACT_MOVE, before, "the up target steers", arg=3)
        g.message(lambda m: m.get("Pos") == smoke.DEL_MAR_SHOP_COUNTER, "at the counter", since=since)
    finally:
        g.up()
    smoke.wait(g.page, lambda: g.controls()["Interact"], "the clerk in reach")
    button_color(g, l["interact"], smoke.GOLD, "Interact lit facing the clerk")
    g.page.screenshot(path="build/layout-interact-enabled-390x844.png")
    since = len(g.incoming)
    g.interact()
    g.message(lambda m: m.get("Result", {}).get("Panel") == "shop", "Interact opens the shop")
    assert not g.errors, g.errors
    g.page.context.close()


def main():
    layouts = smoke.layout_report(set(VIEWPORTS + DESKTOP))
    smoke.DISCORD = smoke.FakeDiscord()
    with TemporaryDirectory() as tmp, sync_playwright() as pw:
        db = Path(tmp) / "game.db"
        child, url = smoke.start(db, smoke.free_addr())
        try:
            browser = pw.chromium.launch()
            overworld(browser, url, db, layouts)
            compact_controls(browser, url, db, layouts)
            battle(browser, url, db, layouts)
            shop(browser, url, db, layouts)
            interact(browser, url, db, layouts)
        finally:
            smoke.stop(child)
    print(f"Passed: live relayout filling the canvas at every shape, daily streak details and tappable D-pad, tabs, party and shop at {len(set(VIEWPORTS))} viewports, "
          "turning between portrait and landscape without reloading; the desktop's compact toolbar, keyboard and touch "
          "input with the D-pad hidden or shown, the saved choice across reloads, and Interact dimmed with nothing in reach.")


if __name__ == "__main__":
    main()
