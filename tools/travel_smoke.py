"""Use the atlas, online list and online trainer profile with the compiled WASM client."""
import json
import subprocess
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import sync_playwright

import browser_smoke as smoke
from layout_smoke import center


def shot_menu(game, rect, label):
    # Inside a primary button, away from its centered label.
    game.color(rect["Min"]["X"] + 6, rect["Min"]["Y"] + 4, smoke.GOLD, label)


def chart_point(report, x, y):
    view = report["atlasView"]
    a, b = view["Min"], view["Max"]
    scale = min((b["X"] - a["X"]) / 224, (b["Y"] - a["Y"]) / 208)
    return round((a["X"] + b["X"]) / 2 + (x - 112) * scale), round((a["Y"] + b["Y"]) / 2 + (y - 104) * scale)


def fly(a, button, dest):
    since = len(a.incoming)
    a.tap(*center(button))
    message = a.message(lambda m: (m.get("Result") or {}).get("Travel"), "fast travel success", since=since)
    assert message["Player"]["Pos"]["Map"] == dest, message
    assert message["Player"]["Party"][1]["HP"] == 0
    a.message(lambda m: m.get("Reset") and m.get("Pos") == message["Player"]["Pos"],
              "immediate world reset at landing", since=since)
    return message["Player"]


def travel(browser, url, db):
    a, b = smoke.Game(browser), smoke.Game(browser)
    starter = {"ID": 1, "Species": 0, "Level": 5, "HP": 48, "PP": [25, 16, 0, 0]}
    flyer = {"ID": 2, "Species": 51, "Level": 3, "HP": 0, "XP": 4, "PP": [0, 0, 0, 0]}
    smoke.seed_save(a, url, db, {"Name": "Ana", "Party": [starter, flyer], "NextID": 3, "Dir": 3,
                                "Pos": {"Map": 0, "X": 23, "Y": 4}})
    smoke.seed_save(b, url, db, {"Name": "Ben", "Party": [starter], "NextID": 2,
                                "Pos": {"Map": 23, "X": 8, "Y": 10}})
    a.launch(url, signed_in=True)
    b.launch(url, signed_in=True)
    ben = b.player(lambda p: p["Pos"]["Map"] == 23)
    b.can_interact()
    b.shot("flying-gym-portrait")
    b.landscape_shot("flying-gym-landscape")
    a.page.bring_to_front()
    a.can_interact()
    a.interact()
    a.message(lambda m: (m.get("Result") or {}).get("Speaker") == "Sign", "read a sign")
    a.page.keyboard.press("m")
    a.page.wait_for_timeout(175)
    a.can_interact()  # Unread dialogue keeps the travel menu from obscuring it.
    a.page.keyboard.press("Escape")

    sizes = [(390, 844), (844, 390)]
    keys = [f"{w}x{h}" for w, h in sizes]
    layouts = json.loads(subprocess.check_output(["go", "run", "./tools/layoutreport", *keys]))
    for (width, height), key, label, district in zip(sizes, keys, ["portrait", "landscape"],
                                                    [(11, 112, 72), (1, 38, 164)]):
        l = layouts[key]
        a.page.set_viewport_size({"width": width, "height": height})
        smoke.interact_ready(a, l["interact"], "overworld controls")
        if label == "portrait":
            # The header's map button opens the atlas; landscape uses the M key.
            r = l["mapButton"]
            a.tap((r["Min"]["X"] + r["Max"]["X"]) // 2, (r["Min"]["Y"] + r["Max"]["Y"]) // 2)
        else:
            a.page.keyboard.press("m")
        current_pin = (112, 184) if label == "portrait" else (112, 72)
        a.color(*chart_point(l, *current_pin), smoke.GOLD, "regional atlas is ready")
        dest, x, y = district
        a.tap(*chart_point(l, x, y))
        shot_menu(a, l["atlasTravel"], "atlas Fast Travel")
        a.shot(f"travel-atlas-{label}")
        p = fly(a, l["atlasTravel"], dest)
        assert p["Visits"] & (1 << dest)
        smoke.interact_ready(a, l["interact"], "atlas closes after the fade")

        since = len(a.incoming)
        a.tap(*l["onlineTop"].values())
        roster = a.message(lambda m: m.get("Riders"), "online list", since=since)["Riders"]
        index = next(i for i, rider in enumerate(roster) if rider["ID"] == ben["ID"])
        assert roster[index]["Map"] == 23
        button = l["riderTravel"][index]
        shot_menu(a, button, "online list Fast Travel to Player")
        a.shot(f"travel-online-{label}")
        if label == "landscape":
            since = len(a.incoming)
            a.tap(*center(l["onlineRows"][index]))
            profile = a.message(lambda m: m.get("Profile"), "online trainer profile", since=since)["Profile"]
            assert profile["Online"] and profile["Map"] == 23
            button = l["profileTravel"]
            shot_menu(a, button, "profile Fast Travel to Player")
            a.shot("travel-profile-landscape")
        since = len(b.incoming)
        p = fly(a, button, 23)
        assert p["Pos"] != ben["Pos"]
        assert p["Visits"] & (1 << 11)
        b.message(lambda m: any(r["ID"] == p["ID"] and r["Pos"] == p["Pos"] for r in m.get("Nearby", [])),
                  "target sees incoming rider", since=since)
        smoke.interact_ready(a, l["interact"], "rider menu closes after the fade")

    since = len(a.incoming)
    a.page.reload()
    a.player(lambda saved: saved["Pos"] == p["Pos"] and saved["Visits"] == p["Visits"], since=since)
    local_riders(a, b, ben)
    assert not (a.errors + b.errors), a.errors + b.errors


def panel(game):
    """The open panel, with the map's details title and Local rider markers; see lowtidePanel."""
    return json.loads(game.page.evaluate("lowtidePanel()"))


def marker(a, ben, name, moved_from=None):
    def find():
        r = next((r for r in panel(a).get("Riders") or [] if r["ID"] == ben["ID"]), None)
        return r if r and (moved_from is None or r["At"] != moved_from) else None
    smoke.wait(a.page, find, name)
    a.page.wait_for_timeout(300)  # Let a step's glide finish.
    return find()["At"]


def step(b, key, pred, name):
    since = len(b.incoming)
    b.page.bring_to_front()
    b.page.keyboard.down(key)
    try:
        return b.message(lambda m: m.get("Pos") and pred(m["Pos"]), name, since=since)["Pos"]
    finally:
        b.page.keyboard.up(key)


def local_riders(a, b, ben):
    """Ben, nearby in the Flying Gym, is marked on Ana's Local map: selecting him names him,
    and his marker follows him, leaves with him and comes back with him, then goes when he
    disconnects."""
    a.page.set_viewport_size({"width": 390, "height": 844})
    a.can_interact()
    a.page.keyboard.press("m")
    menu = a.report()["menu"]
    a.tap(menu["Min"]["X"] + 98, menu["Min"]["Y"] + 17)  # Local
    at = marker(a, ben, "Ben's Local map marker")
    assert panel(a)["MapTitle"] == "Flying Gym"
    a.tap(at["X"], at["Y"])
    smoke.wait(a.page, lambda: panel(a)["MapTitle"] == "Ben", "selecting Ben's marker names him")
    for width, height in [(390, 844), (844, 390), (1280, 800)]:
        a.page.set_viewport_size({"width": width, "height": height})
        a.page.wait_for_timeout(300)
        marker(a, ben, f"Ben's marker at {width}x{height}")
        a.shot(f"localmap-rider-{width}x{height}")
        legend = a.report()["atlasLegend"]
        a.tap(*center(legend))
        smoke.wait(a.page, lambda: panel(a)["MapTitle"] == "Map key", f"map key at {width}x{height}")
        a.page.wait_for_timeout(100)
        a.shot(f"localmap-legend-{width}x{height}")
        a.tap(*center(legend))
        smoke.wait(a.page, lambda: panel(a)["MapTitle"] == "Ben", f"map key hides at {width}x{height}")
    a.page.set_viewport_size({"width": 390, "height": 844})
    at = marker(a, ben, "Ben's marker in portrait")

    step(b, "ArrowDown", lambda p: p["Y"] > ben["Pos"]["Y"], "Ben steps south")
    a.page.bring_to_front()
    moved = marker(a, ben, "Ben's marker follows him", moved_from=at)
    assert moved["Y"] > at["Y"] and moved["X"] == at["X"], (at, moved)
    assert panel(a)["MapTitle"] == "Ben", "the selection follows the rider"

    step(b, "ArrowDown", lambda p: p["Map"] != 23, "Ben leaves the gym")
    a.page.bring_to_front()
    smoke.wait(a.page, lambda: not panel(a).get("Riders"), "Ben's marker goes when he changes maps")
    assert panel(a)["MapTitle"] == "Flying Gym", "a rider who leaves is no longer selected"
    a.shot("localmap-rider-left")

    step(b, "ArrowUp", lambda p: p["Map"] == 23, "Ben comes back into the gym")
    a.page.bring_to_front()
    marker(a, ben, "Ben's marker returns with him")
    b.page.context.close()
    smoke.wait(a.page, lambda: not panel(a).get("Riders"), "Ben's marker goes when he disconnects")


def main():
    smoke.DISCORD = smoke.FakeDiscord()
    Path("build").mkdir(exist_ok=True)
    with TemporaryDirectory(dir="build") as tmp, sync_playwright() as pw:
        db = Path(tmp).resolve() / "travel.db"
        child, url = smoke.start(db, smoke.free_addr())
        try:
            travel(pw.chromium.launch(), url, db)
        finally:
            smoke.stop(child)
    print("Passed: atlas travel, online list/profile travel, discovery, fades, replication and reconnect.")


if __name__ == "__main__":
    main()
