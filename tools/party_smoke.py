"""Check the rider's own profile, Party and Storage in the real client.

The top bar's name opens the rider's own trainer profile where the bar has room for it, and
Menu's My profile opens it everywhere. Run from the repository root after `make`.
"""
import json
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import sync_playwright

import browser_smoke as smoke
from browser_smoke import BUTTON, Game, center, wait
from readme_screenshots import monster, save, seed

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
    wait(g.page, lambda: panel(g) == {"Panel": "profile", "Profile": NAME}, f"{label}: own profile")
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
        finally:
            smoke.stop(child)
    print("Passed: own profile from the top bar name and Menu at every size.")


if __name__ == "__main__":
    main()
