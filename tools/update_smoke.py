"""Check that pages from an older client build reload into the current one, against the compiled server.

Covers a page naming another build, a reload that can't fetch the new build (no reload loop),
a page whose game binary is gone, a genuine outage, and optionally a real release from before
builds were named, which must reload without being sent to sign in:
LEGACY_LOWTIDE=/path/to/old/lowtide python tools/update_smoke.py
"""
import json
import os
import subprocess
import time
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import sync_playwright

import browser_smoke as smoke

STALE = "0000000000000000"


def start(binary, db, addr):
    env = dict(os.environ, PUBLIC_URL=f"http://{addr}", DISCORD_CLIENT_ID=smoke.CLIENT_ID,
               DISCORD_CLIENT_SECRET=smoke.CLIENT_SECRET, DISCORD_URL=smoke.DISCORD.url)
    child = subprocess.Popen([binary, "-addr", addr, "-db", str(db), "-env", str(Path(db).parent / "absent.env")],
                             stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, text=True, env=env)
    line = child.stderr.readline()
    if not smoke.listening(line):
        child.terminate()
        raise RuntimeError(line or "Lowtide did not start")
    return child


class Page:
    """A signed-in game page that records its loads and every connection status it showed."""

    def __init__(self, browser, url, signed_in=False):
        self.g = smoke.Game(browser)
        self.loads, self.statuses = [], []
        self.g.page.on("load", lambda page: self.loads.append(page.url))
        self.g.page.add_init_script(STALE_SCRIPT)
        self.g.launch(url, signed_in=signed_in)

    def build(self):
        return self.g.page.evaluate("document.querySelector('meta[name=\"client-build\"]')?.content ?? null")

    def status(self):
        try:
            s = json.loads(self.g.page.evaluate("window.lowtideConnection ? lowtideConnection() : 'null'") or "null")
        except Exception:  # The page is navigating.
            return None
        if s and (not self.statuses or self.statuses[-1] != s):
            self.statuses.append(s)
        return s

    def wait_status(self, pred, name, timeout=15):
        return smoke.wait(self.g.page, lambda: (s := self.status()) and pred(s) and s, name, timeout)

    def connected(self, name, since=0):
        self.g.message(lambda m: m.get("Player") is not None, name, since=since, timeout=20)
        self.wait_status(lambda s: s["Status"] == "Online", name)

    def reloaded_from(self):
        return self.g.page.evaluate("sessionStorage.getItem('lowtide-reloaded-build')")


STALE_SCRIPT = """
document.addEventListener("DOMContentLoaded", () => {
    const left = Number(localStorage.getItem("smoke-stale-loads") || 0);
    if (left > 0) {
        localStorage.setItem("smoke-stale-loads", left - 1);
        document.querySelector('meta[name="client-build"]').content = "%s";
    }
});
""" % STALE


def stale_page(page, url, times):
    """Make the next `times` loads of the page claim another client build, as an old page would."""
    page.evaluate("n => localStorage.setItem('smoke-stale-loads', n)", times)


def named_build(browser, url):
    p = Page(browser, url)
    current = p.build()
    assert current and len(current) == 16, current
    p.connected("current build connects")
    assert p.reloaded_from() is None

    # One stale load: the server refuses it, the page says so and reloads into the current build.
    stale_page(p.g.page, url, 1)
    loads, since = len(p.loads), len(p.g.incoming)
    p.g.page.reload()
    p.wait_status(lambda s: s["Status"] == "Updating", "update notice", timeout=10)
    assert p.statuses[-1]["Detail"] == "A new version of Lowtide is available. Reloading…", p.statuses
    p.g.page.screenshot(path="build/update-reloading.png")
    smoke.wait(p.g.page, lambda: len(p.loads) >= loads + 2, "automatic reload", timeout=10)
    p.connected("reloaded page connects", since)
    assert p.build() == current
    assert p.reloaded_from() is None, "a connected page forgets the reload"
    assert not any(s["Status"] == "Reconnecting" for s in p.statuses), p.statuses

    # Every load stale, as if a cache kept the old page: one reload, then a retry message.
    stale_page(p.g.page, url, 100)
    loads = len(p.loads)
    p.g.page.reload()
    p.wait_status(lambda s: s["Status"] == "Outdated", "retry message after one reload", timeout=20)
    assert "Reload the page to try again" in p.statuses[-1]["Detail"], p.statuses
    p.g.page.screenshot(path="build/update-needed.png")
    p.g.page.wait_for_timeout(4000)
    assert len(p.loads) == loads + 2, f"reloaded {len(p.loads) - loads - 1} times, not once"
    assert p.status()["Status"] == "Outdated"
    stale_page(p.g.page, url, 0)
    since = len(p.g.incoming)
    p.g.page.reload()
    p.connected("a manual reload with the current build connects", since)
    assert not p.g.errors, p.g.errors
    return p


def missing_binary(browser, url):
    """A page kept from before a deploy names a game binary the server no longer has."""
    p = Page(browser, url)
    p.connected("page connects")
    gone = [1]

    def handle(route):
        if gone[0] > 0:
            gone[0] -= 1
            return route.fulfill(status=404, body="404 page not found")
        route.continue_()

    p.g.page.route("**/game.*.wasm", handle)
    loads, since = len(p.loads), len(p.g.incoming)
    p.g.page.reload(wait_until="commit")
    smoke.wait(p.g.page, lambda: len(p.loads) >= loads + 2, "reload after the binary 404s", timeout=15)
    p.connected("reloaded page connects", since)

    gone[0] = 100
    loads = len(p.loads)
    p.g.page.reload()
    p.g.page.get_by_text("Could not load the game. Reload to try again.").wait_for(timeout=15_000)
    p.g.page.wait_for_timeout(3000)
    assert len(p.loads) == loads + 2, f"reloaded {len(p.loads) - loads - 1} times, not once"
    p.g.page.unroute("**/game.*.wasm")
    p.g.page.context.close()


def outage(p, restart):
    """A real outage still shows the ordinary reconnecting state, and never reloads."""
    loads, since = len(p.loads), len(p.g.incoming)
    child = restart(stop=True)
    p.wait_status(lambda s: s["Status"] == "Reconnecting", "reconnecting after the server stops")
    p.wait_status(lambda s: "Can't reach the server" in s["Detail"], "the usual outage detail", timeout=30)
    p.g.page.screenshot(path="build/update-outage.png")
    assert not any(s["Status"] in ("Updating", "Outdated") for s in p.statuses[-3:]), p.statuses
    child = restart(stop=False)
    p.connected("reconnects once the server is back", since)
    assert len(p.loads) == loads, "an outage doesn't reload the page"
    assert not p.g.errors, p.g.errors
    return child


def legacy(browser, old, tmp):
    """A page from a release before builds were named reloads into the current build after a deploy."""
    db, addr = Path(tmp) / "legacy.db", smoke.free_addr()
    child = start(old, db, addr)
    url = f"http://{addr}"
    try:
        p = Page(browser, url)
        assert p.build() is None, "the old release's page names no build"
        p.g.message(lambda m: m.get("Player") is not None, "old page connects", timeout=20)
        # The old client's only way to "Your session ended. Returning to sign-in…" is a 401
        # from /auth/session, so every session check it makes must succeed.
        sessions = []
        p.g.page.on("response", lambda r: sessions.append(r.status) if "/auth/session" in r.url else None)
        loads, since = len(p.loads), len(p.g.incoming)
        smoke.stop(child)
        child = start("./build/lowtide", db, addr)
        smoke.wait(p.g.page, lambda: len(p.loads) > loads, "the old page reloads by itself", timeout=60)
        assert sessions and all(s == 200 for s in sessions), f"the old page was never sent to sign in: {sessions}"
        assert any(m.get("Player", {}).get("Pos", {}).get("Map") == -1 for m in p.g.incoming[since:]), \
            "the old page reloaded on the legacy update notice"
        p.g.page.locator("canvas").wait_for(timeout=20_000)
        p.g.message(lambda m: m.get("Player") is not None, "current page connects", since=since, timeout=20)
        assert p.build(), "the page now runs the current build"
        p.wait_status(lambda s: s["Status"] == "Online", "online")
        assert not p.g.errors, p.g.errors
    finally:
        smoke.stop(child)


def main():
    Path("build").mkdir(exist_ok=True)
    smoke.DISCORD = smoke.FakeDiscord()
    with TemporaryDirectory() as tmp, sync_playwright() as pw:
        db, addr = Path(tmp) / "game.db", smoke.free_addr()
        child = [start("./build/lowtide", db, addr)]
        url = f"http://{addr}"

        def restart(stop):
            if stop:
                smoke.stop(child[0])
            else:
                child[0] = start("./build/lowtide", db, addr)
            return child[0]

        try:
            browser = pw.chromium.launch()
            p = named_build(browser, url)
            missing_binary(browser, url)
            outage(p, restart)
        finally:
            smoke.stop(child[0])
        legacy_binary = os.environ.get("LEGACY_LOWTIDE")
        if legacy_binary:
            legacy(browser, legacy_binary, tmp)
    print("Passed: current build connects, an older build reloads into the current one, a stale cache stops after "
          "one reload with a retry message, a missing game binary reloads once, a real outage still reconnects"
          + (", and a release from before named builds reloads after a deploy without being sent to sign in." if legacy_binary else "."))


if __name__ == "__main__":
    main()
