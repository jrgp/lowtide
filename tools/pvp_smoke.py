"""Play repeated casual duels between two phones and check their rewards in the real client.

Run from the repository root after `make`; screenshots are written to build/.
"""
import hashlib
import sqlite3
from datetime import datetime, timedelta, timezone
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
    smoke.import_save(db, player_id, save)
    return player_id


def attack(g):
    g.can_attack()
    g.tap(*smoke.center(g.report()["moves"][0]))


def results(g):
    g.read_until(lambda: g.pixel(17, g.h - 20) == GOLD, "duel results")
    return g.message(lambda m: m.get("Result", {}).get("Duel"), "duel summary")["Result"]["Duel"]


def challenge(a, b, b_id):
    # Only replies to this challenge count: a relaunched page keeps the earlier duels' messages.
    since = [len(a.incoming), len(b.incoming)]
    a.can_interact()
    a.open_menu()
    smoke.button_color(a, a.report()["mainMenu"]["Collection"], smoke.BUTTON, "main menu")
    a.tap(*smoke.center(a.report()["nearbyRows"][0]))  # The nearby rider
    a.message(lambda m: m["Kind"] == 8 and m["Profile"]["ID"] == b_id, "rider interaction", since=since[0])
    a.tap(*smoke.center(a.report()["riderMenu"]["Offer to Duel"]))
    b.message(lambda m: m.get("Challenge"), "challenge", since=since[1])
    accept = b.report()["invite"][0]
    smoke.button_color(b, accept, GOLD, "accept button")
    b.tap(*smoke.center(accept))


def rematch(a, b):
    a.tap(17, a.h - 20)  # Rematch on the results screen
    b.message(lambda m: m.get("Challenge"), "rematch invite", since=len(b.incoming) - 1)
    accept = b.report()["invite"][0]
    smoke.button_color(b, accept, GOLD, "accept button")
    b.tap(*smoke.center(accept))


def duel(a, b, b_id, shots=False, again=False):
    """Ana's weak lead falls to Ryan's Burr; her Knap then knocks Burr out."""
    since = [len(a.incoming), len(b.incoming)]
    if again:
        rematch(a, b)
    else:
        challenge(a, b, b_id)
    attack(a)
    attack(b)
    a.switch_to(1, "replacement list")
    attack(a)
    attack(b)
    won = a.message(lambda m: m.get("Result", {}).get("Duel"), "winner summary", since=since[0])["Result"]["Duel"]
    lost = b.message(lambda m: m.get("Result", {}).get("Duel"), "loser summary", since=since[1])["Result"]["Duel"]
    a.read_until(lambda: a.pixel(17, a.h - 20) == GOLD, "winner's results")
    b.read_until(lambda: b.pixel(17, b.h - 20) == GOLD, "loser's results")
    if shots:
        a.shot("pvp-result-winner")
        b.shot("pvp-result-loser")
        a.landscape_shot("pvp-result-winner-landscape")
    return won, lost


def records(a, b, b_id):
    """Walk the record, rivalry and duel screens, and Ryan's view of Ana's profile."""
    a.tap(193, a.h - 28)  # Done
    a.can_interact()
    a.open_menu("Records")
    page = a.message(lambda m: m.get("Records"), "battle record")["Records"]
    assert page["Record"]["Wins"] == 2 and page["Record"]["Streak"] == 2, page
    assert [r["Name"] for r in page["Rivals"]] == ["Ryan"], page
    a.page.wait_for_timeout(300)
    a.shot("pvp-record")
    a.landscape_shot("pvp-record-landscape")
    tap_until(a, lambda: a.tap(*RIVAL_ROW), lambda m: m.get("History"), "rivalry")
    history = a.message(lambda m: m.get("History"), "rivalry")["History"]
    assert history["Rival"]["Name"] == "Ryan" and len(history["Duels"]) == 2, history
    a.page.wait_for_timeout(300)
    a.shot("pvp-rivalry")
    a.landscape_shot("pvp-rivalry-landscape")
    tap_until(a, lambda: a.tap(*DUEL_ROW), lambda m: m.get("Detail"), "duel detail")
    detail = a.message(lambda m: m.get("Detail"), "duel detail")["Detail"]
    assert detail["Turns"] == 2 and detail["Sides"][1]["Team"][0]["Species"] == 2, detail
    a.page.wait_for_timeout(300)
    a.tap(*TEAM_CARD)
    a.page.wait_for_timeout(300)
    a.shot("pvp-duel-detail")
    a.landscape_shot("pvp-duel-detail-landscape")

    b.tap(193, b.h - 28)  # Done
    b.can_interact()
    b.open_menu()
    b.color(60, 78, smoke.BUTTON, "main menu")
    b.tap(*smoke.center(b.report()["nearbyRows"][0]))  # The nearby rider
    b.message(lambda m: m.get("Profile", {}).get("Name") == "Ana", "rider interaction")
    # The server allows one rider interaction per 250 ms (peer.allowInteraction); a rider
    # reaching for the next button takes longer than that, so wait it out like they would.
    b.page.wait_for_timeout(300)
    b.tap(*smoke.center(b.report()["riderMenu"]["View trainer profile"]))
    profile = b.message(lambda m: (m.get("Profile") or {}).get("Rivalry"), "profile with rivalry")["Profile"]
    assert profile["Rivalry"]["Losses"] == 2 and profile["Record"]["Wins"] == 2, profile
    b.page.wait_for_timeout(300)
    b.shot("pvp-profile")
    b.landscape_shot("pvp-profile-landscape")


def absent(a, b, b_id, url):
    """Ryan leaves mid-duel and loses by disconnect; his results screen waits for his return."""
    a.launch(url, signed_in=True)
    b.launch(url, signed_in=True)
    challenge(a, b, b_id)
    a.player(lambda p: p["Battle"] is not None)
    b.page.goto("about:blank")
    won = a.message(lambda m: (m.get("Result") or {}).get("Duel"), "disconnect win", since=len(a.incoming) - 1, timeout=25)
    assert won["Result"]["Duel"]["Reason"] == "disconnect", won
    since = len(b.incoming)
    b.launch(url, signed_in=True)
    lost = b.message(lambda m: (m.get("Result") or {}).get("Duel"), "returning rider's results", since=since)["Result"]["Duel"]
    assert lost["Result"] == -1 and lost["Reason"] == "disconnect", lost
    assert lost["Rivalry"]["Losses"] == 3 and lost["Lifetime"]["Losses"] == 3, lost
    b.read_until(lambda: b.pixel(17, b.h - 20) == GOLD, "returning rider's results screen")
    b.page.wait_for_timeout(300)
    b.shot("pvp-result-returning")
    since = len(b.incoming)
    b.launch(url, signed_in=True)
    b.page.wait_for_timeout(500)
    assert not any((m.get("Result") or {}).get("Duel") for m in b.incoming[since:]), "results are shown once"


def offline_directory(a, b, b_id, browser, url):
    """Open the paged directory and follow an offline rider back to shared history."""
    for i in range(3):
        ctx = browser.new_context()
        try:
            smoke.DISCORD.user = smoke.discord_user(100 + i)
            assert ctx.request.get(url + "/auth/discord/login").ok
        finally:
            ctx.close()
    b.page.goto("about:blank")
    start = len(a.incoming)
    a.launch(url, signed_in=True)
    a.message(lambda m: m.get("Online") == 1, "other rider is offline", since=start)
    a.can_interact()
    tap_until(a, lambda: a.tap(*a.report()["onlineTop"].values()), lambda m: len(m.get("Riders", [])) == 1, "online tab")
    start = len(a.incoming)
    a.tap(116, 75)  # All Players
    first = a.message(lambda m: m.get("Directory"), "first directory page", since=start)["Directory"]
    assert first["More"] and len(first["Riders"]) == 4, first
    a.page.wait_for_timeout(300)  # Directory request rate limit.
    a.shot("directory-portrait")
    start = len(a.incoming)
    a.tap(192, a.h - 28)  # Next
    last = a.message(lambda m: (m.get("Directory") or {}).get("Query", {}).get("Page") == 1,
                     "next directory page", since=start)["Directory"]
    assert not last.get("More") and len(last["Riders"]) == 1, last

    a.page.wait_for_timeout(300)
    start = len(a.incoming)
    a.tap(40, a.h - 28)  # Prev
    riders = a.message(lambda m: m.get("Directory"), "previous directory page", since=start)["Directory"]["Riders"]
    assert [r["ID"] for r in riders] == [r["ID"] for r in first["Riders"]]
    (i, rider), = [(i, r) for i, r in enumerate(riders) if r["ID"] == b_id]
    assert not rider.get("Online") and rider["LastSeen"] > 0, rider

    size = a.page.viewport_size
    a.page.set_viewport_size({"width": size["height"], "height": size["width"]})
    a.page.wait_for_timeout(400)
    a.shot("directory-landscape")
    w, _, _, _, _ = a.layout()
    start = len(a.incoming)
    a.tap(w // 4 * (1 + 2 * (i % 2)), 110 + 39 * (i // 2))
    profile = a.message(lambda m: m["Kind"] == 9, "offline trainer profile", since=start)["Profile"]
    assert profile["ID"] == b_id and profile["Rivalry"]["Wins"] == 2 and profile["Record"]["Losses"] == 2, profile
    a.shot("directory-offline-profile-landscape")
    start = len(a.incoming)
    a.tap(3 * w // 4, 140)  # Rivalry history
    history = a.message(lambda m: m.get("History"), "offline rivalry history", since=start)["History"]
    assert history["Rival"]["ID"] == b_id and len(history["Duels"]) == 2, history
    a.tap(w - 40, 46)  # Back to profile
    a.page.set_viewport_size(size)
    a.page.wait_for_timeout(400)
    a.shot("directory-offline-profile-portrait")
    a.tap(193, 46)  # Back to the same directory page.
    tap_until(a, lambda: a.tap(120, 110 + 39 * i), lambda m: m["Kind"] == 9, "reopen offline profile")


def tap_until(g, tap, pred, name):
    since = len(g.incoming)
    tap()
    g.message(pred, name, since=since)


# Portrait positions in the record and rivalry screens.
RIVAL_ROW = (120, 218)
DUEL_ROW = (120, 206)
TEAM_CARD = (30, 145)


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
            yesterday = (datetime.now(timezone.utc).date() - timedelta(days=1)).isoformat()
            with sqlite3.connect(db) as conn:
                conn.execute("INSERT INTO player_streaks VALUES (?, 3, 3, ?)", (b_id, yesterday))
            a.launch(url, signed_in=True)
            b.launch(url, signed_in=True)

            won, lost = duel(a, b, b_id, shots=True)
            assert won["Result"] == 1 and lost["Result"] == -1, (won, lost)
            assert won["Rewards"] == [{"Species": 8, "XP": 203, "Level": 30, "Reached": 31}], won
            assert lost["Rewards"] == [{"Species": 2, "XP": 30, "StreakXP": 15, "Level": 49, "Reached": 50}], lost
            ana = a.player(lambda p: p["Battle"] is None and p["Party"][1]["XP"] != 654)
            ryan = b.player(lambda p: p["Battle"] is None and p["Party"][0]["Level"] == 50)
            assert ana["Party"][0]["HP"] == 1 and ana["Party"][1]["HP"] == 163, "pre-duel HP is restored, plus level-up HP"
            assert ryan["Party"][0]["HP"] == 5, "a level-up adds HP to the pre-duel value"
            assert ana["Bag"][0] == 5 and ryan["Bag"][0] == 6, "the daily reward is independent of the rival's streak"
            assert won["Rivalry"]["Wins"] == 1 and lost["Rivalry"]["Losses"] == 1, (won, lost)

            # The winner asks for a rematch from the results screen; both must accept again.
            since = len(b.incoming)
            won, lost = duel(a, b, b_id, again=True)
            assert won["Rivalry"]["Wins"] == 2 and won["Rivalry"]["Streak"] == 2, won
            assert lost["Lifetime"]["Losses"] == 2, lost
            assert lost["Lifetime"]["XP"] == 60, lost
            assert b.player(lambda p: p["Battle"] is None, since=since)["Bag"][0] == 6, "rematch doesn't re-award a Snare"
            a.shot("pvp-result-rematch")
            records(a, b, b_id)
            offline_directory(a, b, b_id, browser, url)
            absent(a, b, b_id, url)
            assert not a.errors and not b.errors, (a.errors, b.errors)
        finally:
            stop(child)
    print("Passed: duel and streak XP, level-ups, party restoration, records, returning rider results, paged directory, and offline profiles and rivalry history.")


if __name__ == "__main__":
    main()
