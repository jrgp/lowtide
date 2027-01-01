"""Check the rider's own profile, Party, Storage and monster profiles in the real client.

The top bar's name opens the rider's own trainer profile where the bar has room for it, and
Settings' My profile opens it everywhere. Party shows a whole party of six on one page and
Storage as many monsters as the screen fits, paged with Prev/Next, Page Up/Down and the
mouse wheel. A card opens its monster's profile, whose Lead, Move to Storage, Tonic and Add
to Party act on it there; Back returns to the same tab, page and card. Run from the
repository root after `make`.
"""
import json
import math
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import sync_playwright

import browser_smoke as smoke
from browser_smoke import BUTTON, Game, center, wait
from readme_screenshots import BASE_HP, monster, save, seed

SESSION = Path.home() / ".copilot/session-state/37dd089f-1799-4d31-986b-6362b0780a54/files"
SHOTS, PROFILES = SESSION / "party", SESSION / "monster-profile"
ACT_DIRECTORY_PROFILE = 28
NAME = "Rider 1"
SIZES = [(390, 844, True), (844, 390, True), (1280, 800, False), (1920, 1080, False)]
# Monster profiles, at the sizes reviewed and on the shortest phone, where they scroll.
PROFILE_SIZES = [(390, 844, True), (844, 390, True), (1280, 800, False), (360, 780, True), (320, 568, True),
                 (360, 540, True)]
LONG = "Captain Marisol Vega of the Lantern Cove Harbour"  # as long as a Discord name gets
ACT_ITEM, ACT_DEPOSIT, ACT_WITHDRAW, ACT_LEAD = 6, 10, 11, 12
TONIC = 2
CAUGHT, TRADED, STARTER = 1, 2, 3


def shot(g, name):
    """Save a screenshot to build/ and, when the session folder exists, beside the report."""
    g.shot(f"party-{name}")
    if SHOTS.parent.exists():
        SHOTS.mkdir(exist_ok=True)
        g.page.screenshot(path=str(SHOTS / f"after-{name}.png"))


def panel(g):
    """The open panel and the profile it shows; see lowtidePanel."""
    return json.loads(g.page.evaluate("lowtidePanel()"))


def opens(g, name, label):
    """Wait for the rider's own profile, asked for with ActDirectoryProfile and their ID."""
    wait(g.page, lambda: (v := panel(g))["Panel"] == "profile" and v["Profile"] == NAME, f"{label}: own profile")
    me = g.player(lambda p: True)["ID"]
    assert any(i[0] == ACT_DIRECTORY_PROFILE and i[1] == me for i in g.outgoing), f"{label}: asked for the rider's own profile"
    shot(g, name)


def back(g, where, label):
    g.tap(*center(g.report()["back"]))
    wait(g.page, lambda: panel(g)["Panel"] == where, f"{label}: Back returns to {where or 'the map'}")


def toolbar(g):
    """The toolbar's buttons: phones keep the D-pad, desktops start with the compact toolbar."""
    return g.report() if g.mobile else g.report()["compact"]


def state():
    s = save(NAME, 32, (0, 10, 11, 2))
    s["Party"] = [monster(1, 57, 12, [0]), monster(2, 51, 18, [0]), monster(3, 51, 18, [0], hp=20)]
    s["NextID"] = 4
    return s


def profile(browser, url, db, w, h, mobile):
    g = Game(browser, mobile=mobile)
    g.page.set_viewport_size({"width": w, "height": h})
    seed(g, url, db, state())
    g.launch(url, signed_in=True)
    tag, report = f"{w}x{h}", g.report()
    wait(g.page, lambda: panel(g)["Panel"] == "", f"{tag}: overworld")
    name = report["headerName"]
    if w > h:
        # The name sits in the top bar: a pressable button that opens the profile at once.
        x, y = name["Min"]["X"] + 8, (name["Min"]["Y"] + name["Max"]["Y"]) // 2
        assert name["Max"]["X"] - name["Min"]["X"] >= 40 and name["Max"]["Y"] - name["Min"]["Y"] >= 20, name
        g.page.wait_for_timeout(300)
        g.tap(x, y)
        opens(g, f"profile-header-{tag}", tag)
        back(g, "", tag)
    else:
        assert name["Max"]["X"] == name["Min"]["X"], f"{tag}: portrait's bar has no room for the name"
    # Settings' My profile works at every size, and Back leads to Settings again.
    g.outgoing.clear()
    g.tap(*center(report["settings"]))
    wait(g.page, lambda: panel(g)["Panel"] == "settings", f"{tag}: Settings")
    button = report["settingsRows"]["My profile"]
    smoke.button_color(g, button, BUTTON, f"{tag}: My profile row")
    shot(g, f"settings-{tag}")
    g.tap(*center(button))
    opens(g, f"profile-settings-{tag}", f"{tag} Settings")
    back(g, "settings", f"{tag} Settings")
    back(g, "", f"{tag} Settings")
    # Menu shows the Progress dashboard instead of the old profile and riders list.
    g.tap(*center(toolbar(g)["menuButton"]))
    wait(g.page, lambda: panel(g)["Panel"] == "main", f"{tag}: Menu")
    smoke.button_color(g, report["mainMenu"]["Monsters caught"], BUTTON, f"{tag}: Monsters caught button")
    shot(g, f"menu-{tag}")
    assert not g.errors, g.errors
    g.page.close()


def stocked():
    """A full Party with two pairs of the same species, and 65 monsters in Storage."""
    s = save(NAME, 32, (0, 10, 11, 2))
    s["Party"] = [monster(1, 57, 12, [0]), monster(2, 51, 18, [0]), monster(3, 51, 21, [0], hp=20),
                  monster(4, 59, 15, [0]), monster(5, 57, 30, [0], hp=0), monster(6, 52, 9, [0])]
    species = sorted(BASE_HP)
    s["Storage"] = [monster(10 + i, species[i % len(species)], 5 + i % 40, [0]) for i in range(65)]
    s["NextID"] = 100
    return s


def crop(img, g, r):
    """The screenshot's pixels inside a UI rectangle."""
    k = img.width / g.page.viewport_size["width"]
    (x0, y0), (x1, y1) = g.xy(r["Min"]["X"], r["Min"]["Y"]), g.xy(r["Max"]["X"], r["Max"]["Y"])
    return img.crop((round(x0 * k), round(y0 * k), round(x1 * k), round(y1 * k))).tobytes()


def showing(g, where, page, label):
    return wait(g.page, lambda: (v := panel(g))["Panel"] == where and v["Page"] == page and v, label)


def result(g, start, end, since):
    """Wait for the server's result text, which names the monster between start and end."""
    def said(m):
        text = (m.get("Result") or {}).get("Text", "")
        return text.startswith(start) and text.endswith(end)
    g.message(said, start + "…" + end, since=since)


def roster(browser, url, db, w, h, mobile):
    g = Game(browser, mobile=mobile)
    g.page.set_viewport_size({"width": w, "height": h})
    seed(g, url, db, stocked())
    g.launch(url, signed_in=True)
    tag, report = f"{w}x{h}", g.report()
    party, storage = report["roster"]["party"], report["roster"]["storage"]
    wait(g.page, lambda: panel(g)["Panel"] == "", f"{tag}: overworld")
    g.page.wait_for_timeout(300)
    g.tap(*center(toolbar(g)["party"]))
    v = showing(g, "party", 0, f"{tag}: Party")
    assert v["Shown"] == [1, 2, 3, 4, 5, 6] and v["Pages"] == 1, f"{tag}: the whole party on one page: {v}"
    assert party["prev"]["Max"]["X"] == 0, f"{tag}: no page controls for six"
    g.page.wait_for_timeout(300)
    img = g.shot()
    cards = party["cards"]
    # Same species, told apart by level and HP: Glintfang (2, 3) and the 57 pair (1, 5).
    for a, b in [(1, 2), (0, 4)]:
        assert crop(img, g, cards[a]) != crop(img, g, cards[b]), f"{tag}: cards {a} and {b} look the same"
    shot(g, f"party-{tag}")

    # Move the sixth to Storage from its profile: it leaves the party and lands at Storage's end.
    g.tap(*center(cards[5]))
    wait(g.page, lambda: (v := panel(g))["Panel"] == "monster" and v["Selected"] == 6, f"{tag}: the sixth's profile")
    since = len(g.incoming)
    g.tap(*center(panel(g)["Controls"]["Move to Storage"]))
    result(g, "Moved ", " to Storage.", since)
    g.player(lambda p: len(p["Party"]) == 5 and len(p["Storage"]) == 66, since=since)
    wait(g.page, lambda: (v := panel(g))["Panel"] == "monster" and "Add to Party" not in v["Controls"],
         f"{tag}: the profile stays open")
    g.tap(*center(panel(g)["Controls"]["back"]))
    wait(g.page, lambda: (v := panel(g))["Panel"] == "party" and v["Shown"] == [1, 2, 3, 4, 5], f"{tag}: five left in the Party")
    g.page.wait_for_timeout(300)
    shot(g, f"party-selected-{tag}")

    g.tap(*center(party["tabs"][1]))
    v = showing(g, "storage", 0, f"{tag}: Storage")
    per = storage["perPage"]
    assert v["Shown"] == list(range(10, 10 + per)), f"{tag}: Storage's first page: {v}"
    assert v["Pages"] == math.ceil(66 / per), f"{tag}: {v['Pages']} pages of {per}"
    g.page.wait_for_timeout(300)
    shot(g, f"storage-{tag}")
    g.tap(*center(storage["next"]))
    v = showing(g, "storage", 1, f"{tag}: Next")
    assert v["Shown"][0] == 10 + per, v
    g.page.keyboard.press("PageDown")
    showing(g, "storage", 2, f"{tag}: Page Down")
    if not mobile:
        g.page.mouse.move(*g.xy(*center(storage["cards"][0])))
        g.page.mouse.wheel(0, 120)
        showing(g, "storage", 3, f"{tag}: wheel down")
        g.page.mouse.wheel(0, -120)
        showing(g, "storage", 2, f"{tag}: wheel up")
    g.page.keyboard.press("PageUp")
    showing(g, "storage", 1, f"{tag}: Page Up")
    g.tap(*center(storage["prev"]))
    showing(g, "storage", 0, f"{tag}: Prev")
    last = v["Pages"] - 1
    for page in range(1, last + 1):
        g.page.keyboard.press("PageDown")
        v = showing(g, "storage", page, f"{tag}: page {page + 1}")
    assert v["Shown"][-1] == 6, f"{tag}: the stored monster ends the last page: {v}"
    g.page.keyboard.press("PageDown")
    g.page.wait_for_timeout(200)
    assert panel(g)["Page"] == last, f"{tag}: Page Down stops on the last page"
    g.page.wait_for_timeout(300)
    shot(g, f"storage-last-{tag}")

    # Add it back to the Party from the last page's profile; Back returns to that page.
    g.tap(*center(storage["cards"][len(v["Shown"]) - 1]))
    wait(g.page, lambda: (v := panel(g))["Panel"] == "monster" and v["Selected"] == 6, f"{tag}: the stored one's profile")
    since = len(g.incoming)
    g.tap(*center(panel(g)["Controls"]["actions"]))
    result(g, "Added ", " to your Party.", since)
    g.player(lambda p: len(p["Party"]) == 6 and p["Party"][5]["ID"] == 6, since=since)
    wait(g.page, lambda: (v := panel(g))["Panel"] == "monster" and "Lead" in v["Controls"], f"{tag}: now a Party monster's profile")
    g.page.keyboard.press("Escape")
    showing(g, "storage", last, f"{tag}: Escape returns to Storage's last page")
    g.tap(*center(party["tabs"][0]))
    wait(g.page, lambda: (v := panel(g))["Panel"] == "party" and v["Shown"] == [1, 2, 3, 4, 5, 6] and v["Pages"] == 1,
         f"{tag}: back in the Party")
    assert not g.errors, g.errors
    g.page.close()


def provenance():
    """A Party of a caught, a traded, a starter and a legacy monster, and Storage holding 30."""
    s = save(NAME, 32, (0, 10, 11, 2))
    caught = monster(1, 2, 16, [6, 7, 0, 1]) | {"Origin": {"Kind": CAUGHT, "Map": 19}}
    traded = monster(2, 13, 14, [0, 4], hp=12) | {"Origin": {"Kind": TRADED, "From": "Marisol Vega"}}
    starter = monster(3, 0, 13, [0, 2, 3, 1]) | {"Origin": {"Kind": STARTER, "Map": 0}}
    caught["PP"][1] = 0
    long = monster(5, 21, 24, [8, 9, 10, 11]) | {"Origin": {"Kind": TRADED, "From": LONG}}
    s["Party"] = [caught, traded, starter, monster(4, 51, 18, [0, 2]), long]
    species = sorted(BASE_HP)
    s["Storage"] = [monster(10 + i, species[i % len(species)], 5 + i % 40, [0, 1, 2])
                    | ({"Origin": {"Kind": CAUGHT, "Map": 14}} if i % 2 else {}) for i in range(30)]
    s["NextID"] = 100
    return s


def review(g, name):
    """Save a monster profile shot for review, beside the report."""
    w, h = g.page.viewport_size.values()
    g.page.wait_for_timeout(300)
    if SESSION.exists():
        PROFILES.mkdir(exist_ok=True)
        g.page.screenshot(path=str(PROFILES / f"{name}-{w}x{h}.png"))


def roster_ops(g):
    return [i for i in g.outgoing if i and i[0] in (ACT_ITEM, ACT_DEPOSIT, ACT_WITHDRAW, ACT_LEAD)]


def opened(g, ident, origin, label):
    return wait(g.page, lambda: (v := panel(g))["Panel"] == "monster" and v["Selected"] == ident and v["Origin"] == origin and v,
                f"{label}: profile of {ident}")


def monster_profiles(browser, url, db, w, h, mobile):
    g = Game(browser, mobile=mobile)
    g.page.set_viewport_size({"width": w, "height": h})
    seed(g, url, db, provenance())
    g.launch(url, signed_in=True)
    tag, report = f"{w}x{h}", g.report()
    party, storage = report["roster"]["party"], report["roster"]["storage"]
    wait(g.page, lambda: panel(g)["Panel"] == "", f"{tag}: overworld")
    g.page.wait_for_timeout(300)
    g.tap(*center(toolbar(g)["party"]))
    showing(g, "party", 0, f"{tag}: Party")
    g.outgoing.clear()

    # A card opens its profile; the press that opened it does nothing on the profile.
    g.tap(*center(party["cards"][1]))
    v = opened(g, 2, "Traded from Marisol Vega", f"{tag} traded")
    review(g, "traded-from-party")
    # Taps where Party's cards and tabs were do nothing on the profile.
    for r in party["cards"][:4] + party["tabs"]:
        if not any(r["Min"]["X"] < c["Max"]["X"] and c["Min"]["X"] < r["Max"]["X"] and
                   r["Min"]["Y"] < c["Max"]["Y"] and c["Min"]["Y"] < r["Max"]["Y"] for c in v["Controls"].values()):
            g.tap(*center(r))
    g.page.wait_for_timeout(300)
    assert (u := panel(g))["Panel"] == "monster" and u["Selected"] == 2, f"{tag}: taps under the profile went through: {u}"
    assert not roster_ops(g), f"{tag}: the profile sent {roster_ops(g)}"

    # Its actions act on it and keep the profile open.
    since = len(g.incoming)
    g.tap(*center(v["Controls"]["Tonic"]))
    result(g, "Used a Tonic", "", since)
    g.player(lambda p: p["Party"][1]["HP"] > 12, since=since)
    g.page.wait_for_timeout(300)
    assert (u := panel(g))["Panel"] == "monster" and u.get("Notice") == "Used a Tonic.", f"{tag}: the profile shows its Tonic: {u}"
    assert [i[:2] for i in roster_ops(g)] == [[ACT_ITEM, 2 << 8 | TONIC]], f"{tag}: one Tonic on the traded monster: {roster_ops(g)}"

    # Back returns to Party with the card still selected, and doesn't go on to close Party.
    g.tap(*center(v["Controls"]["back"]))
    wait(g.page, lambda: (u := panel(g))["Panel"] == "party" and u["Selected"] == 2, f"{tag}: Back to Party, card 2 selected")
    g.page.wait_for_timeout(300)
    assert panel(g)["Panel"] == "party", f"{tag}: Back stopped at Party"

    for card, ident, origin, name in [(0, 1, "Caught on Old Spanish Trail", "caught"), (2, 3, "Starter chosen in Del Mar", "starter"),
                                      (3, 4, "Origin unknown", "legacy"), (4, 5, "Traded from " + LONG, "long")]:
        g.tap(*center(party["cards"][card]))
        v = opened(g, ident, origin, f"{tag} {name}")
        assert "Notice" not in v, f"{tag}: another monster's Tonic message carried over to {name}: {v}"
        review(g, f"{name}-from-party")
        if v.get("MaxScroll"):
            # The profile scrolls with its buttons, Page Down/Up and a finger.
            g.tap(*center(v["Controls"]["down"]))
            wait(g.page, lambda: panel(g).get("Scroll", 0) > 0, f"{tag}: scrolled down")
            g.page.keyboard.press("End")
            wait(g.page, lambda: (u := panel(g)).get("Scroll") == u["MaxScroll"], f"{tag}: End")
            review(g, f"{name}-scrolled")
            g.page.keyboard.press("PageUp")
            wait(g.page, lambda: panel(g).get("Scroll", 0) < v["MaxScroll"], f"{tag}: Page Up")
            g.page.keyboard.press("Home")
            wait(g.page, lambda: panel(g).get("Scroll", 0) == 0, f"{tag}: Home")
            view = v["Controls"]["view"]
            x, y = center(view)
            if mobile:
                g.down(x, y)
                for step in range(1, 6):
                    g.points[1] = g.xy(x, y - 8 * step)
                    g.touch("touchMove", g.points)
                    g.page.wait_for_timeout(40)
                g.up()
                wait(g.page, lambda: panel(g).get("Scroll", 0) > 0, f"{tag}: dragged")
        g.page.keyboard.press("Escape")
        wait(g.page, lambda: (u := panel(g))["Panel"] == "party" and u["Selected"] == ident, f"{tag}: Escape to Party")
    assert not roster_ops(g)[1:], f"{tag}: opening and leaving profiles sent {roster_ops(g)}"

    # Storage: open a card on the second page; Back returns to that page and card.
    g.tap(*center(party["tabs"][1]))
    showing(g, "storage", 0, f"{tag}: Storage")
    g.tap(*center(storage["next"]))
    v = showing(g, "storage", 1, f"{tag}: Storage page 2")
    ident = v["Shown"][1]
    g.tap(*center(storage["cards"][1]))
    v = opened(g, ident, "Caught on Overseas Road" if (ident - 10) % 2 else "Origin unknown", f"{tag} stored")
    assert set(v["Controls"]) == {"back", "up", "down", "view", "actions"}, f"{tag}: a stored monster's profile only adds it: {v}"
    assert "Notice" not in v, f"{tag}: a stale message on the stored monster's profile: {v}"
    review(g, "from-storage")
    g.tap(*center(v["Controls"]["back"]))
    u = showing(g, "storage", 1, f"{tag}: Back to Storage page 2")
    assert u["Selected"] == ident, f"{tag}: the card stays selected: {u}"
    assert not roster_ops(g)[1:], f"{tag}: {roster_ops(g)}"
    assert not g.errors, g.errors
    g.page.close()


def main():
    Path("build").mkdir(exist_ok=True)
    smoke.DISCORD = smoke.FakeDiscord()
    with TemporaryDirectory(dir="build") as tmp, sync_playwright() as pw:
        db = Path(tmp) / "game.db"
        child, url = smoke.start(db, smoke.free_addr())
        try:
            with pw.chromium.launch() as browser:
                for w, h, mobile in SIZES:
                    profile(browser, url, db, w, h, mobile)
                    roster(browser, url, db, w, h, mobile)
                for w, h, mobile in PROFILE_SIZES:
                    monster_profiles(browser, url, db, w, h, mobile)
        finally:
            smoke.stop(child)
    print("Passed: own profile from the top bar name and Settings, the Menu, Party, Storage and monster profiles, at every size.")


if __name__ == "__main__":
    main()
