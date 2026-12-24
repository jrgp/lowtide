"""Check the rider's own profile, Party and Storage in the real client.

The top bar's name opens the rider's own trainer profile where the bar has room for it, and
Menu's My profile opens it everywhere. Party shows a whole party of six on one page and
Storage as many monsters as the screen fits, paged with Prev/Next, Page Up/Down and the
mouse wheel; Move to Storage and Add to Party move monsters between them. Run from the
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

SHOTS = Path.home() / ".copilot/session-state/37dd089f-1799-4d31-986b-6362b0780a54/files/party"
ACT_DIRECTORY_PROFILE = 28
NAME = "Rider 1"
SIZES = [(390, 844, True), (844, 390, True), (1280, 800, False), (1920, 1080, False)]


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
    # Menu's My profile works at every size, and Back leads to Menu again.
    g.outgoing.clear()
    g.tap(*center(toolbar(g)["menuButton"]))
    wait(g.page, lambda: panel(g)["Panel"] == "main", f"{tag}: Menu")
    button = report["mainMenu"]["My profile"]
    smoke.button_color(g, button, BUTTON, f"{tag}: My profile button")
    shot(g, f"menu-{tag}")
    g.tap(*center(button))
    opens(g, f"profile-menu-{tag}", f"{tag} Menu")
    back(g, "main", f"{tag} Menu")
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

    # Move the sixth to Storage: it leaves the party and lands at Storage's end.
    g.tap(*center(cards[5]))
    g.page.wait_for_timeout(300)
    shot(g, f"party-selected-{tag}")
    since = len(g.incoming)
    g.tap(*center(party["actions"][1]))
    result(g, "Moved ", " to Storage.", since)
    g.player(lambda p: len(p["Party"]) == 5 and len(p["Storage"]) == 66, since=since)
    wait(g.page, lambda: panel(g)["Shown"] == [1, 2, 3, 4, 5], f"{tag}: five left in the Party")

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

    # Add it back to the Party from the last page.
    g.tap(*center(storage["cards"][len(v["Shown"]) - 1]))
    g.page.wait_for_timeout(200)
    since = len(g.incoming)
    g.tap(*center(storage["add"]))
    result(g, "Added ", " to your Party.", since)
    g.player(lambda p: len(p["Party"]) == 6 and p["Party"][5]["ID"] == 6, since=since)
    wait(g.page, lambda: (v := panel(g))["Panel"] == "party" and v["Shown"] == [1, 2, 3, 4, 5, 6] and v["Pages"] == 1,
         f"{tag}: back in the Party")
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
        finally:
            smoke.stop(child)
    print("Passed: own profile from the top bar name and Menu, and Party and Storage, at every size.")


if __name__ == "__main__":
    main()
