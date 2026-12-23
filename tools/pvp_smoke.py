"""Play repeated casual duels between two phones and check their rewards in the real client.

Run from the repository root after `make`; screenshots are written to build/.
"""
import hashlib
import json
import sqlite3
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import sync_playwright

import browser_smoke as smoke
from browser_smoke import GOLD, Game, free_addr, start, stop


def monster(id_, species, level, hp, xp=0):
    # Learned [1] gives a single move, the 100%-accurate Bump, so knockouts are predictable.
    return {"ID": id_, "Species": species, "Level": level, "XP": xp, "HP": hp, "PP": [25, 0, 0, 0], "Learned": [1, 0, 0, 0]}


def seed(game, url, db, name, pos, party):
    """Sign in without a page and replace the new rider's save."""
    ctx = game.page.context
    smoke.DISCORD.user = game.user
    response = ctx.request.get(url + "/auth/discord/login")
    assert response.ok and response.url == url + "/", response.url
    token = next(c["value"] for c in ctx.cookies() if c["name"] == "lowtide_session")
    digest = hashlib.sha256(bytes.fromhex(token)).digest()
    save = {"Name": name, "Party": party, "NextID": 10, "Bag": [5, 0, 3], "Money": 140,
            "Pos": pos, "Dir": 2, "Turn": 1, "Visits": 1}
    with sqlite3.connect(db) as conn:
        player_id = conn.execute("SELECT player_id FROM sessions WHERE token_hash=?", (digest,)).fetchone()[0]
        assert conn.execute("UPDATE players SET state=? WHERE id=?", (json.dumps(save), player_id)).rowcount == 1
    return player_id


def attack(g):
    g.can_attack()
    g.tap(52, g.h - 85)


def results(g):
    g.color(17, g.h - 20, GOLD, "duel results")
    return g.message(lambda m: m.get("Result", {}).get("Duel"), "duel summary")["Result"]["Duel"]


def challenge(a, b, b_id):
    a.can_talk()
    a.tap(175, a.h - 25)  # Guide
    a.tap(100, 140)  # The nearby rider
    a.message(lambda m: m["Kind"] == 8 and m["Profile"]["ID"] == b_id, "rider interaction")
    a.tap(100, 147)  # Challenge to duel
    b.message(lambda m: m.get("Challenge"), "challenge")
    b.color(20, b.h - 85, GOLD, "accept button")
    b.tap(120, b.h - 78)


def duel(a, b, b_id, shots=False):
    """Ana's weak lead falls to Ryan's Burr; her Knap then knocks Burr out."""
    since = [len(a.incoming), len(b.incoming)]
    challenge(a, b, b_id)
    attack(a)
    attack(b)
    a.color(125, a.h - 102, GOLD, "replacement list")
    a.tap(175, a.h - 96)
    attack(a)
    attack(b)
    won = a.message(lambda m: m.get("Result", {}).get("Duel"), "winner summary", since=since[0])["Result"]["Duel"]
    lost = b.message(lambda m: m.get("Result", {}).get("Duel"), "loser summary", since=since[1])["Result"]["Duel"]
    a.color(17, a.h - 20, GOLD, "winner's results")
    b.color(17, b.h - 20, GOLD, "loser's results")
    if shots:
        a.shot("pvp-result-winner")
        b.shot("pvp-result-loser")
    return won, lost


def main():
    Path("build").mkdir(exist_ok=True)
    smoke.DISCORD = smoke.FakeDiscord()
    with TemporaryDirectory() as tmp, sync_playwright() as pw:
        db = Path(tmp) / "game.db"
        child, url = start(db, free_addr())
        try:
            browser = pw.chromium.launch()
            a, b = Game(browser), Game(browser)
            seed(a, url, db, "Ana", {"Map": 0, "X": 6, "Y": 12}, [monster(1, 9, 2, 1), monster(2, 8, 30, 159, 654)])
            b_id = seed(b, url, db, "Ryan", {"Map": 0, "X": 7, "Y": 12}, [monster(1, 2, 49, 1, 917)])
            a.launch(url, signed_in=True)
            b.launch(url, signed_in=True)

            won, lost = duel(a, b, b_id, shots=True)
            assert won["Result"] == 1 and lost["Result"] == -1, (won, lost)
            assert won["Rewards"] == [{"Species": 8, "XP": 203, "Level": 30, "Reached": 31}], won
            assert lost["Rewards"] == [{"Species": 2, "XP": 15, "Level": 49, "Reached": 50}], lost
            ana = a.player(lambda p: p["Battle"] is None and p["Party"][1]["XP"] != 654)
            ryan = b.player(lambda p: p["Battle"] is None and p["Party"][0]["Level"] == 50)
            assert ana["Party"][0]["HP"] == 1 and ana["Party"][1]["HP"] == 163, "pre-duel HP is restored, plus level-up HP"
            assert ryan["Party"][0]["HP"] == 5, "a level-up adds HP to the pre-duel value"
            assert not a.errors and not b.errors, (a.errors, b.errors)
        finally:
            stop(child)
    print("Passed: duel XP for both riders, level-ups, party restoration and results screens.")


if __name__ == "__main__":
    main()
