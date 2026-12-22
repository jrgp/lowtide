"""Verify mobile onboarding, lazy LPC previews and appearance selection."""
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import sync_playwright

import browser_smoke as smoke


def main():
    smoke.DISCORD = smoke.FakeDiscord()
    with TemporaryDirectory() as tmp, sync_playwright() as pw:
        child, url = smoke.start(Path(tmp) / "game.db", smoke.free_addr())
        try:
            g = smoke.Game(pw.chromium.launch())
            looks = []
            g.page.on("request", lambda r: looks.append(r.url) if "/assets/look-" in r.url else None)
            g.launch(url)
            g.color(23, g.h - 30, (52, 79, 83), "onboarding appearance button")
            assert not looks
            g.tap(64, g.h - 26)
            y = 30 + (g.h - 150) // 2
            for _ in range(6):
                g.tap(36, y + 52)
            smoke.wait(g.page, lambda: looks, "one of the new LPC appearances loads")
            g.color(74, y + 114, smoke.GOLD, "preview ready")
            g.shot("appearance-mobile")
            first = len(g.incoming)
            g.tap(120, y + 116)
            selected = g.player(lambda p: p.get("Appearance", 0) >= 21, since=first)
            assert not selected["Party"]
            g.tap(204, 43)
            g.starter(0)
            g.page.reload()
            restored = g.player(lambda p: p.get("Party") and p["Appearance"] == selected["Appearance"])
            assert restored["ID"] == selected["ID"]
            assert not g.errors, g.errors
        finally:
            smoke.stop(child)
    print("Passed: lazy appearance preview, selection before starter, and restore.")


if __name__ == "__main__":
    main()
