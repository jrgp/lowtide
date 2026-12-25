"""Trade monsters between two riders in two browser contexts, at phone and desktop sizes.

Each pair of riders meets in Lowtide; one offers to trade from the nearby rider menu, the
other accepts, both pick a monster, and both confirm. The script checks the swap in both
clients and in the saved database, plus a declined invitation and a trade canceled midway.

Run from the repository root after `make`; screenshots are written to build/.
"""
import os
import shutil
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import sync_playwright

import browser_smoke as smoke
from browser_smoke import BUTTON, GOLD, Game, center, free_addr, start, stop
from pvp_smoke import seed
from readme_screenshots import monster

SIZES = [(390, 844), (844, 390), (1280, 800)]
PAIRS = [("Ana", "Ben"), ("Cora", "Dev"), ("Eli", "Fay")]
TRADE = 16


def rider(browser, size):
    g = Game(browser, mobile=size != (1280, 800))
    g.page.set_viewport_size({"width": size[0], "height": size[1]})
    return g


def caught(*species):
    return sum(1 << s for s in species)


def overworld(g):
    """The overworld controls: desktops hide the D-pad, so theirs are the compact ones."""
    return g.report() if g.mobile else g.report()["compact"]


def ready(g):
    smoke.button_color(g, overworld(g)["talk"], GOLD, "overworld controls enabled")


def view(g, pred, name, since=0):
    """The latest trade view matching pred."""
    return g.message(lambda m: m["Kind"] == TRADE and m.get("Trade") and pred(m["Trade"]), name, since=since)["Trade"]


def ended(g, error, since):
    return g.message(lambda m: m["Kind"] == TRADE and not m.get("Trade") and error in m.get("Error", ""), "trade ended: " + error, since=since)


def invite(a, b, b_id, shot=None):
    """A offers B a trade from the main menu's nearby riders; returns B's invitation."""
    ready(a)
    rep = a.report()
    since = len(b.incoming)
    a.tap(*center(overworld(a)["menuButton"]))
    smoke.button_color(a, rep["mainMenu"]["Collection"], BUTTON, "main menu")
    a.tap(*center(rep["nearbyRows"][0]))
    a.message(lambda m: m["Kind"] == 8 and m["Profile"]["ID"] == b_id, "rider interaction")
    a.page.wait_for_timeout(300)  # peer.allowInteraction: one rider interaction per 250 ms.
    smoke.button_color(a, rep["riderMenu"]["Offer to Trade"], GOLD, "Offer to Trade")
    if shot:
        shot()
    a.tap(*center(rep["riderMenu"]["Offer to Trade"]))
    return b.message(lambda m: (m.get("Challenge") or {}).get("Trade"), "trade invitation", since=since)["Challenge"]


def answer(b, row):
    """B's invitation buttons: 0 accepts, 1 declines."""
    r = b.report()["controls"]
    x, y = r["Min"]["X"] + 6, r["Min"]["Y"] + 6 + 12 + 36 * row
    button = {"Min": {"X": x, "Y": y}, "Max": {"X": r["Max"]["X"] - 6, "Y": y + 30}}
    smoke.button_color(b, button, GOLD if row == 0 else BUTTON, "invitation buttons")
    b.page.wait_for_timeout(300)
    b.tap(*center(button))


def pick(g, tab, card, since):
    """Offer the card'th monster of Party (tab 0) or Storage (tab 1) from the picker."""
    roster = g.report()["roster"]["party"]
    smoke.button_color(g, roster["tabs"][0], GOLD, "trade picker opens on Party")
    if tab:
        g.tap(*center(roster["tabs"][1]))
        smoke.button_color(g, roster["tabs"][1], GOLD, "Storage tab")
    g.tap(*center(roster["cards"][card]))
    smoke.button_color(g, roster["add"], GOLD, "Offer this monster")
    g.page.wait_for_timeout(300)
    g.tap(*center(roster["add"]))
    return view(g, lambda t: t.get("Mine"), "own offer", since)


def confirm(g, since):
    button = g.report()["trade"]["confirm"]
    smoke.button_color(g, button, GOLD, "Confirm trade enabled")
    g.page.wait_for_timeout(300)
    g.tap(*center(button))


def keep(g, name, files):
    g.page.wait_for_timeout(300)
    g.shot(name)
    shutil.copy(f"build/{name}.png", files / f"{name}.png")


def trade(a, b, b_id, size, files, *, storage, cancel):
    tag = f"{size[0]}x{size[1]}"
    since = [len(a.incoming), len(b.incoming)]
    offer = invite(a, b, b_id, lambda: keep(a, f"trade-rider-{tag}", files))
    assert offer["Rider"]["Name"] == a.player(lambda p: True)["Name"], offer
    keep(b, f"trade-invite-{tag}", files)
    answer(b, 0)
    t = view(a, lambda t: t["Initiator"] and not t.get("Mine"), "A's new trade", since[0])
    assert view(b, lambda t: not t.get("Initiator"), "B's new trade", since[1])["ID"] == t["ID"]

    # A's picker opens at once; B waits for A's offer before choosing a reply.
    mine = pick(a, 1 if storage else 0, 0 if storage else 1, since[0])["Mine"]
    theirs = view(b, lambda t: t.get("Theirs"), "A's offer reaches B", since[1])["Theirs"]
    assert theirs == mine, (theirs, mine)
    keep(b, f"trade-offered-{tag}", files)
    if cancel:
        b.page.wait_for_timeout(300)
        b.tap(*center(b.report()["trade"]["cancel"]))
        ended(b, "Nothing was traded", since[1])
        ended(a, "canceled the trade", since[0])
        ready(a)
        ready(b)
        return None

    b.page.wait_for_timeout(300)
    b.tap(*center(b.report()["trade"]["offer"]))  # Pick monster
    if size == (390, 844):
        roster = b.report()["roster"]["party"]
        b.tap(*center(roster["cards"][1]))
        smoke.button_color(b, roster["add"], GOLD, "B's choice")
        keep(b, f"trade-pick-{tag}", files)
    reply = pick(b, 0, 1, since[1])["Mine"]
    t = view(a, lambda t: t.get("Theirs") and t.get("Mine"), "both offers on A", since[0])
    assert t["Theirs"] == reply and t["Mine"] == mine, t
    confirm(a, since[0])
    t = view(b, lambda t: t.get("Confirmed") and t["Confirmed"][1], "A's confirmation on B", since[1])
    assert t["Mine"] == reply and t["Theirs"] == mine, t
    keep(b, f"trade-confirm-{tag}", files)
    confirm(b, since[1])
    done = [g.message(lambda m: "Traded" in ((m.get("Result") or {}).get("Text") or ""), "trade notice", since=s)
            for g, s in ((a, since[0]), (b, since[1]))]
    ready(a)
    ready(b)
    keep(a, f"trade-done-{tag}", files)
    return mine, reply, [d["Player"] for d in done]


def swapped(save, gone, got, where):
    """The save's monsters, checking gone left and got arrived in its place with the next ID."""
    monsters = save["Party"] + (save.get("Storage") or [])
    assert all(m["ID"] != gone["ID"] or m["Species"] != gone["Species"] for m in monsters), (gone, monsters)
    arrived = next(m for m in save[where] if m["Species"] == got["Species"] and m["Level"] == got["Level"])
    assert arrived["XP"] == got["XP"] and arrived["HP"] == got["HP"] and arrived["PP"] == got["PP"], (arrived, got)
    assert arrived["Learned"] == got["Learned"] and arrived["ID"] == 10, arrived
    assert save["NextID"] == 11, save["NextID"]
    assert save["Caught"] >> got["Species"] & 1 and save["Caught"] >> gone["Species"] & 1, "collection keeps both species"


def main():
    Path("build").mkdir(exist_ok=True)
    files = Path(os.environ.get("TRADE_SHOTS", "build/trade"))
    files.mkdir(parents=True, exist_ok=True)
    smoke.DISCORD = smoke.FakeDiscord()
    with TemporaryDirectory() as tmp, sync_playwright() as pw:
        db = Path(tmp) / "game.db"
        child, url = start(db, free_addr())
        try:
            browser = pw.chromium.launch()
            for i, size in enumerate(SIZES):
                a, b = rider(browser, size), rider(browser, size)
                one = [monster(1, 0, 12, [0, 1]), monster(2, 20, 14, [0, 2, 3])]
                stored = [monster(3, 13, 11, [0, 4, 5])]
                two = [monster(1, 2, 13, [6, 7, 0, 1]), monster(2, 27, 12, [0, 2])]
                a_id = seed(a, url, db, PAIRS[i][0], {"Map": 0, "X": 6, "Y": 12}, one)
                b_id = seed(b, url, db, PAIRS[i][1], {"Map": 0, "X": 7, "Y": 12}, two)
                for g, pid, extra in ((a, a_id, {"Storage": stored, "Caught": caught(0, 20, 13)}), (b, b_id, {"Caught": caught(2, 27)})):
                    save = smoke.export_save(db, pid) | extra
                    smoke.import_save(db, pid, save)
                    g.launch(url, signed_in=True)

                if i == 0:
                    # A declined invitation changes nothing; the next waits out the invite cooldown.
                    since = len(a.incoming)
                    invite(a, b, b_id)
                    answer(b, 1)
                    a.message(lambda m: m["Kind"] == 4 and "declined" in m.get("Error", ""), "declined", since=since)
                    ready(a)
                    a.page.wait_for_timeout(7200)
                if i == 1:
                    trade(a, b, b_id, size, files, storage=False, cancel=True)
                    for g, pid in ((a, a_id), (b, b_id)):
                        assert [m["Species"] for m in smoke.export_save(db, pid)["Party"]] == ([0, 20] if g is a else [2, 27])
                    a.page.wait_for_timeout(7200)

                mine, reply, (pa, pb) = trade(a, b, b_id, size, files, storage=i == 0, cancel=False)
                where = "Storage" if i == 0 else "Party"
                for p, save, gone, got, place in ((pa, smoke.export_save(db, a_id), mine, reply, where),
                                                  (pb, smoke.export_save(db, b_id), reply, mine, "Party")):
                    swapped(save, gone, got, place)
                    swapped(p, gone, got, place)
                assert not a.errors and not b.errors, (a.errors, b.errors)
                a.page.context.close()
                b.page.context.close()
        finally:
            stop(child)
    print("Passed: trades at 390x844, 844x390 and 1280x800, a declined invitation and a canceled trade.")


if __name__ == "__main__":
    main()
