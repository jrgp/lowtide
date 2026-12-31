"""Verify the collection and a pending learned move in the real mobile UI."""
import re
import sqlite3
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import sync_playwright

import browser_smoke as smoke
from screenshots import place


def main():
    smoke.DISCORD = smoke.FakeDiscord()
    with TemporaryDirectory() as tmp, sync_playwright() as pw:
        db = Path(tmp) / "game.db"
        child, url = smoke.start(db, smoke.free_addr())
        try:
            g = smoke.Game(pw.chromium.launch())
            place(g, url, db, ("content", 0, 14, 11, 3))
            with sqlite3.connect(db) as conn:
                player_id = conn.execute("SELECT id FROM players").fetchone()[0]
            state = smoke.export_save(db, player_id)
            state["Party"][0].update(Species=10, Level=14, Learned=[41, 42, 44, 48], Pending=1 << 45)
            smoke.import_save(db, player_id, state)
            g.launch(url, signed_in=True)
            g.can_interact()
            g.open_menu("Collection")
            g.tap(202, 77)  # Next page; Chips is first
            g.page.wait_for_timeout(250)
            assert any(re.search(r"/assets/[0-9a-f]+/beast-10\.png", u) for u in g.page.evaluate(
                "performance.getEntriesByType('resource').map(r => r.name)"))
            g.shot("collection-mobile")
            g.landscape_shot("collection-landscape")
            g.tap(204, 47)  # Back to the main menu
            g.tap(*g.MENU["Learn moves"])
            g.shot("learning-mobile")
            g.landscape_shot("learning-landscape")
            start = len(g.incoming)
            g.tap(120, 119)  # Replace slot 1
            learned = g.player(lambda p: p["Party"][0].get("Learned", [0])[0] == 46, since=start)
            assert learned["Party"][0]["PP"][0] == 12
            assert not learned["Party"][0].get("Pending")
            start = len(g.incoming)
            g.page.reload()
            g.player(lambda p: p["Party"][0]["Learned"][0] == 46, since=start)
            assert not g.errors, g.errors
        finally:
            smoke.stop(child)
    print("Passed: lazy collection artwork, pending move replacement, and restore.")


if __name__ == "__main__":
    main()
