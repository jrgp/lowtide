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
                                "Pos": {"Map": 0, "X": 8, "Y": 11}})
    smoke.seed_save(b, url, db, {"Name": "Ben", "Party": [starter], "NextID": 2,
                                "Pos": {"Map": 23, "X": 8, "Y": 10}})
    a.launch(url, signed_in=True)
    b.launch(url, signed_in=True)
    ben = b.player(lambda p: p["Pos"]["Map"] == 23)
    b.can_talk()
    b.shot("flying-gym-portrait")
    b.landscape_shot("flying-gym-landscape")
    a.page.bring_to_front()
    a.can_talk()
    a.talk()
    a.message(lambda m: (m.get("Result") or {}).get("Speaker") == "Sign", "read a sign")
    a.page.keyboard.press("m")
    a.page.wait_for_timeout(175)
    a.can_talk()  # Unread dialogue keeps the travel menu from obscuring it.
    a.page.keyboard.press("Escape")

    sizes = [(390, 844), (844, 390)]
    keys = [f"{w}x{h}" for w, h in sizes]
    layouts = json.loads(subprocess.check_output(["go", "run", "./tools/layoutreport", *keys]))
    for (width, height), key, label, district in zip(sizes, keys, ["portrait", "landscape"],
                                                    [(11, 112, 72), (1, 38, 164)]):
        l = layouts[key]
        a.page.set_viewport_size({"width": width, "height": height})
        shot_menu(a, l["talk"], "overworld controls")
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
        shot_menu(a, l["talk"], "atlas closes after the fade")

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
        shot_menu(a, l["talk"], "rider menu closes after the fade")

    since = len(a.incoming)
    a.page.reload()
    a.player(lambda saved: saved["Pos"] == p["Pos"] and saved["Visits"] == p["Visits"], since=since)
    assert not (a.errors + b.errors), a.errors + b.errors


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
