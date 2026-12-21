"""Play the compiled WASM client with real browser input and WebSockets."""
import hashlib
import io
import json
import sqlite3
import subprocess
import time
from pathlib import Path
from tempfile import TemporaryDirectory

import msgpack
from PIL import Image
from playwright.sync_api import sync_playwright


GOLD = (245, 188, 121)
LEAF = (135, 205, 151)


def start(db, addr):
    child = subprocess.Popen(
        ["./build/lowtide", "-addr", addr, "-db", str(db)],
        stdout=subprocess.DEVNULL,
        stderr=subprocess.PIPE,
        text=True,
    )
    line = child.stderr.readline()
    if "is ready at " not in line:
        child.terminate()
        child.wait(timeout=10)
        raise RuntimeError(line or "Lowtide did not start")
    return child, line.split("is ready at ")[1].strip()


def stop(child):
    child.terminate()
    child.wait(timeout=10)
    if child.returncode:
        raise RuntimeError(child.stderr.read())
    child.stderr.close()


def wait(page, pred, name, timeout=7):
    end = time.monotonic() + timeout
    while time.monotonic() < end:
        if value := pred():
            return value
        page.wait_for_timeout(20)
    raise AssertionError(f"Timed out: {name}")


class Game:
    def __init__(self, browser, mobile=True):
        size = {"width": 390, "height": 844} if mobile else {"width": 1280, "height": 800}
        self.page = browser.new_page(viewport=size, is_mobile=mobile, has_touch=mobile)
        self.mobile = mobile
        self.cdp = self.page.context.new_cdp_session(self.page)
        self.incoming, self.outgoing, self.errors = [], [], []
        self.points = {}
        self.tap_id = 10
        self.page.on("pageerror", lambda exc: self.errors.append(str(exc)))
        self.page.on("websocket", self.watch)

    def watch(self, ws):
        ws.on("framereceived", lambda raw: self.incoming.append(msgpack.unpackb(raw, raw=False)))
        ws.on("framesent", lambda raw: self.outgoing.append(msgpack.unpackb(raw, raw=False)))

    def launch(self, url):
        self.page.goto(url)
        self.page.locator("canvas").wait_for(timeout=20_000)
        self.message(lambda m: m.get("Player") is not None, "initial rider", timeout=20)
        assert self.page.locator("button").count() == 0

    def message(self, pred, name, *, since=0, timeout=7):
        return wait(self.page, lambda: next((m for m in self.incoming[since:] if pred(m)), None), name, timeout)

    def player(self, pred, *, since=0):
        return self.message(lambda m: m.get("Player") and pred(m["Player"]), "rider state", since=since)["Player"]

    def layout(self):
        w, h = self.page.viewport_size.values()
        if w > h:
            lw, lh = min(535, max(425, w * 240 // h)), 240
        else:
            lw, lh = 240, min(600, max(340, h * 240 // w))
        return lw, lh, min(w / lw, h / lh), w, h

    def xy(self, x, y):
        lw, lh, s, w, h = self.layout()
        return round((w - lw * s) / 2 + x * s), round((h - lh * s) / 2 + y * s)

    @property
    def h(self):
        return self.layout()[1]

    def shot(self, name=None):
        data = self.page.screenshot(path=f"build/{name}.png" if name else None)
        return Image.open(io.BytesIO(data)).convert("RGB")

    def pixel(self, x, y):
        return self.shot().getpixel(self.xy(x, y))

    def color(self, x, y, rgb, name):
        wait(self.page, lambda: self.pixel(x, y) == rgb, name)

    def touch(self, event, points):
        self.cdp.send("Input.dispatchTouchEvent", {"type": event, "touchPoints": [
            {"x": x, "y": y, "id": pid} for pid, (x, y) in points.items()
        ]})

    def down(self, x, y, pid=1):
        self.points[pid] = self.xy(x, y)
        self.touch("touchStart", self.points)

    def up(self, pid=1):
        point = self.points.pop(pid)
        self.touch("touchEnd", {pid: point} if self.points else {})

    def cancel(self):
        self.points.clear()
        self.touch("touchCancel", {})

    def next_touch(self):
        self.tap_id = 10 + (self.tap_id - 9) % 20
        return self.tap_id

    def tap(self, x, y):
        if self.mobile:
            pid = self.next_touch()
            self.down(x, y, pid)
            self.page.wait_for_timeout(48)  # Keep the contact across at least one Ebitengine update.
            self.up(pid)
        else:
            self.page.mouse.click(*self.xy(x, y), delay=48)

    def starter(self, i):
        y = 28 + max(58, (self.h - 36 - 101) // 2) + 64
        x = 16 + i * (72 if self.mobile else 132)
        self.color(x + 7, y + 4, GOLD, "starter card rendered")
        self.tap(x + 25, y + 13)
        return self.player(lambda p: p.get("Party") and p["Party"][0]["Species"] == i)

    def pad(self, direction):
        return {"up": (57, self.h-92), "left": (26, self.h-62),
                "right": (86, self.h-62), "down": (56, self.h-32)}[direction]

    def talk(self):
        self.tap(175, self.h-83)

    def move_until(self, dir_, pred, where):
        since = len(self.incoming)
        pid = self.next_touch()
        self.down(*self.pad(dir_), pid)
        try:
            return self.message(lambda m: m.get("Pos") and pred(m["Pos"]), where, since=since)
        finally:
            self.up(pid)

    def can_talk(self):
        self.color(115, self.h-95, GOLD, "overworld controls enabled")

    def can_attack(self):
        self.color(15, self.h-102, GOLD, "battle controls enabled")

    def bump(self):
        self.tap(56, self.h-89)


def multiplayer(browser, url):
    a, b = Game(browser), Game(browser, mobile=False)
    map_requests = []
    a.page.on("request", lambda r: map_requests.append(r.url) if "/maps/atlas" in r.url or "/atlas" in r.url else None)
    a.launch(url)
    a.shot("starter-mobile")
    one = a.starter(0)
    b.launch(url)
    two = b.starter(1)
    assert one["ID"] != two["ID"]
    a.message(lambda m: any(n["ID"] == two["ID"] for n in m.get("Nearby", [])), "remote avatar")
    b.page.keyboard.down("ArrowRight")
    b.message(lambda m: m.get("Pos", {}).get("X", 0) >= 8, "continuous keyboard movement")
    b.page.keyboard.up("ArrowRight")
    b.shot("town-desktop")

    a.page.bring_to_front()
    a.can_talk()
    a.tap(175, a.h-25)  # Guide
    a.tap(100, 140)  # Nearby rider entry
    b.message(lambda m: m.get("From", {}).get("ID") == one["ID"], "duel invite")
    b.page.bring_to_front()
    b.tap(b.layout()[0]-89, 134)
    a.player(lambda p: p.get("Battle", {}).get("Duel") if p.get("Battle") else False)
    a.page.bring_to_front()
    a.can_attack()
    a.tap(144, a.h-17)  # Forfeit via the battle menu
    a.can_talk()

    a.down(*a.pad("right"))
    a.color(75, a.h-72, LEAF, "visible pressed direction")
    a.message(lambda m: m.get("Pos", {}).get("X", 0) >= 8, "held touch moves multiple tiles")
    a.down(223, 11, pid=2)
    a.message(lambda m: m.get("Pos", {}).get("X", 0) >= 11, "other finger does not stop movement")
    a.up(pid=1)
    # Observe for longer than a movement interval to catch stuck input.
    a.page.wait_for_timeout(40)
    before = len(a.outgoing)
    a.page.wait_for_timeout(350)
    assert not any(i[0] == 1 for i in a.outgoing[before:]), "released touch kept sending movement"
    a.up(pid=2)

    for event, cancel in (("touchcancel", a.cancel), ("blur", lambda: a.page.evaluate("window.dispatchEvent(new Event('blur'))"))):
        before = len(a.outgoing)
        a.down(*a.pad("right"))
        wait(a.page, lambda: len(a.outgoing) > before, f"movement before {event}")
        cancel()
        wait(a.page, lambda: a.pixel(75, a.h-72) != LEAF, f"direction released after {event}")
        a.page.wait_for_timeout(155)
        before = len(a.outgoing)
        a.page.wait_for_timeout(350)
        assert not any(i[0] == 1 for i in a.outgoing[before:]), f"{event} kept moving"
        if a.points:
            a.up()
    a.shot("town-mobile")

    assert not map_requests, "atlas data or artwork was loaded before opening it"
    atlas(a, b)
    assert {u.split("?")[0].rsplit("/", 1)[-1] for u in map_requests} == {"atlas", "atlas.png", "atlas-icons.png"}

    # Walk out of town and visually verify that the map swap has a black wipe.
    since = len(a.incoming)
    a.down(*a.pad("right"))
    crossed = a.message(lambda m: m.get("Pos", {}).get("Map") == 1, "map exit", since=since)
    assert crossed["Visits"] & 3 == 3
    wait(a.page, lambda: max(a.pixel(117, 52)) < 95, "map fade")
    a.up()
    a.can_talk()
    a.page.set_viewport_size({"width": 844, "height": 390})
    a.shot("town-landscape")
    a.page.set_viewport_size({"width": 390, "height": 844})
    a.can_talk()
    a.move_until("right", lambda p: p["X"] >= 6, "route brush entrance")
    since = len(a.incoming)
    a.move_until("up", lambda p: p["Y"] <= 10, "inside route brush")
    for i in range(65):
        if any(m.get("Player", {}).get("Battle") for m in a.incoming[since:]):
            break
        a.tap(*a.pad("right" if i % 2 == 0 else "left"))
        a.page.wait_for_timeout(155)
    wild = a.message(lambda m: m.get("Player", {}).get("Battle"), "wild encounter", since=since)
    assert wild["Player"]["Battle"]["Wild"]
    a.can_attack()
    a.shot("wild-mobile")
    a.page.reload()
    a.page.locator("canvas").wait_for(timeout=20_000)
    a.can_attack()
    assert not a.errors and not b.errors, (a.errors, b.errors)
    return a, b


def atlas(a, b):
    a.tap(175, a.h-25)  # Guide
    a.tap(184, a.h-22)  # Map
    a.color(15, 37, GOLD, "portrait atlas controls")

    chart_bottom = a.h - 121

    def chart_point(x, y, w, h):
        scale = min(202 / w, (chart_bottom - 75) / h)
        return (round(120 + (x - w / 2) * scale),
                round((61 + chart_bottom) / 2 + (y - h / 2) * scale))

    def title():
        return a.shot().crop((*a.xy(17, chart_bottom+9), *a.xy(180, chart_bottom+23))).tobytes()

    # Wait for the first regional draw, not just its buttons.
    del_mar = chart_point(31, 143, 208, 180)
    a.color(*del_mar, GOLD, "visited Del Mar marker")
    a.shot("atlas-region-mobile")
    initial = title()
    a.tap(*chart_point(149, 141, 208, 180))
    wait(a.page, lambda: title() != initial, "tap selects a regional district")
    a.shot("atlas-gym-mobile")

    old = len(b.incoming)
    b.page.bring_to_front()
    b.page.keyboard.down("ArrowLeft")
    b.message(lambda m: m.get("Pos"), "other rider moves while atlas open", since=old)
    b.page.keyboard.up("ArrowLeft")
    a.page.bring_to_front()
    a.tap(102, 44)  # Local
    a.page.wait_for_timeout(160)
    initial = title()
    a.tap(*chart_point(7.5*4, 10.5*4, 128, 96))
    wait(a.page, lambda: title() != initial, "local nurse landmark selectable")
    a.shot("atlas-local-mobile")
    nurse = title()
    a.tap(*chart_point(31.5*4, 12*4, 128, 96))
    wait(a.page, lambda: title() != nurse, "local route exit selectable")
    a.tap(163, a.h-32)
    a.shot("atlas-legend-mobile")
    a.tap(163, a.h-32)

    def chart_sample():
        return a.shot().crop((*a.xy(56, 110), *a.xy(186, 182))).tobytes()

    before = len(a.outgoing)
    initial = chart_sample()
    a.down(95, 220, 3)
    a.down(145, 220, 4)
    a.page.wait_for_timeout(80)
    a.points.update({3: a.xy(60, 220), 4: a.xy(180, 220)})
    a.touch("touchMove", a.points)
    wait(a.page, lambda: chart_sample() != initial, "pinch zoom changes local chart")
    a.up(3)
    a.up(4)
    zoomed = chart_sample()
    a.down(110, 160, 5)
    a.page.wait_for_timeout(60)
    a.points[5] = a.xy(75, 182)
    a.touch("touchMove", a.points)
    wait(a.page, lambda: chart_sample() != zoomed, "drag pans local chart")
    a.cancel()
    a.tap(38, a.h-32)  # Center
    a.page.set_viewport_size({"width": 844, "height": 390})
    a.page.wait_for_timeout(160)
    a.shot("atlas-landscape")
    a.tap(a.layout()[0]-37, 44)
    a.page.set_viewport_size({"width": 390, "height": 844})
    a.can_talk()
    assert not any(i[0] == 1 for i in a.outgoing[before:]), "map gesture sent overworld movement"

    b.page.bring_to_front()
    b.page.keyboard.press("m")
    b.color(17, 37, GOLD, "desktop atlas opens with M")
    b.page.mouse.move(*b.xy(160, 125))
    b.page.mouse.wheel(0, -180)
    b.page.keyboard.press("c")
    before = len(b.outgoing)
    b.page.keyboard.down("ArrowRight")
    b.page.keyboard.press("Escape")
    b.page.wait_for_timeout(300)
    b.page.keyboard.up("ArrowRight")
    assert b.pixel(17, 37) != GOLD, "Escape did not close the atlas while panning"
    assert not any(i[0] == 1 for i in b.outgoing[before:]), "held pan key leaked into movement"
    a.page.bring_to_front()


def seed(game, url, db, mode):
    # Real SQLite save fixtures make knockouts and level-ups deterministic.
    ctx = game.page.context
    response = ctx.request.post(url+"/session", headers={"Origin": url})
    assert response.status == 204
    token = next(c["value"] for c in ctx.cookies() if c["name"] == "lowtide_session")
    digest = hashlib.sha256(bytes.fromhex(token)).digest()
    ally = {"ID": 1, "Species": 0, "Level": 5, "XP": 125, "HP": 48, "PP": [25, 16, 0, 0]}
    foe = {"ID": 0, "Species": 9, "Level": 3, "HP": 1, "PP": [25, 20, 0, 0]}
    save = {"Party": [ally], "NextID": 2, "Bag": [5, 0, 3], "Money": 140,
            "Pos": {"Map": 1, "X": 17, "Y": 10}, "Dir": 3, "Turn": 1}
    if mode == "defeat":
        ally.update(HP=1, XP=0)
        foe.update(Level=50, HP=227, PP=[25, 0, 0, 0])
    if mode == "shop":
        save["Pos"] = {"Map": 0, "X": 14, "Y": 11}
    if mode in ("victory", "defeat", "capture"):
        save["Battle"] = {"Wild": True, "Title": "Wild Pogo", "Foes": [foe],
                          "Log": ["Wild Pogo appeared!"]}
    with sqlite3.connect(db) as conn:
        assert conn.execute("UPDATE players SET state=? WHERE token_hash=?", (json.dumps(save), digest)).rowcount == 1


def battles(browser, url, db):
    for mode in ("shop", "trainer", "victory", "capture", "defeat"):
        a = Game(browser)
        seed(a, url, db, mode)
        a.launch(url)
        if mode == "shop":
            a.can_talk()
            a.talk()
            a.message(lambda m: m.get("Result", {}).get("Panel") == "shop", "shop opened")
            a.color(165, 115, GOLD, "shop buy button drawn")
            a.tap(190, 122)
            a.player(lambda p: p["Money"] == 70 and p["Bag"][1] == 1)
        elif mode == "trainer":
            a.can_talk()
            since = len(a.incoming)
            a.talk()
            a.message(lambda m: m.get("Player", {}).get("Battle"), "trainer started", since=since)
            a.color(15, a.h-70, GOLD, "trainer introduction blocks battle controls")
            before = len(a.outgoing)
            a.bump()
            assert not any(i[0] == 4 for i in a.outgoing[before:])
            a.can_attack()
            a.shot("battle-mobile")
        elif mode == "capture":
            a.can_attack()
            a.tap(89, a.h-16)  # Bag
            a.color(15, a.h-102, GOLD, "snare button")
            a.tap(56, a.h-89)
            res = a.message(lambda m: any(b["Kind"] == 5 for b in m.get("Result", {}).get("Beats", [])),
                            "resolved capture")
            beat = res["Result"]["Beats"][0]
            assert beat["Text"] == "You threw a Snare." and res["Player"]["Bag"][0] == 4
            wait(a.page, lambda: a.pixel(15, a.h-102) != GOLD, "capture anticipation blocks battle actions")
            a.color(15, a.h-70, GOLD, "capture Continue button")
            a.shot("capture-mobile")
            if beat["Value"] > 0:
                a.can_talk()
            elif res["Player"]["Battle"]["Active"] == 0:
                a.can_attack()
        else:
            a.can_attack()
            since = len(a.incoming)
            a.bump()
            final = a.message(lambda m: m.get("Result", {}).get("Beats") and not m["Player"].get("Battle"),
                              f"{mode} on the server", since=since)
            beats = [b["Kind"] for b in final["Result"]["Beats"]]
            assert beats == ([1, 1, 2, 6] if mode == "victory" else [1, 2]), beats
            before = len(a.outgoing)
            a.bump()
            assert not any(i[0] == 4 for i in a.outgoing[before:]), "attack sent during faint/reward sequence"
            wait(a.page, lambda: max(a.pixel(115, 65)) < 95, f"{mode} fade to black")
            a.shot(f"{mode}-mobile")
            a.can_talk()
            if mode == "victory":
                assert final["Player"]["Party"][0]["Level"] == 6 and final["Player"]["Money"] == 157
            else:
                assert final["Player"]["Pos"]["Map"] == 0 and final["Player"]["Party"][0]["HP"] == 48
        assert not a.errors, a.errors
        a.page.context.close()


def main():
    Path("build").mkdir(exist_ok=True)
    with TemporaryDirectory() as tmp, sync_playwright() as pw:
        db = Path(tmp) / "game.db"
        child, url = start(db, "127.0.0.1:0")
        try:
            browser = pw.chromium.launch()
            mobile, desktop = multiplayer(browser, url)
            battles(browser, url, db)
        finally:
            stop(child)
        marks = [len(g.incoming) for g in (mobile, desktop)]
        child, _ = start(db, url.removeprefix("http://"))
        try:
            for g, species, map_id, since in zip((mobile, desktop), (0, 1), (1, 0), marks):
                p = g.player(lambda p: p["Party"][0]["Species"] == species and p["Pos"]["Map"] == map_id, since=since)
                assert bool(p.get("Battle")) == (g is mobile)
                assert p["Visits"] == (3 if g is mobile else 1)
                assert not g.errors, g.errors
        finally:
            stop(child)
    print("Passed: real WASM canvas, keyboard, held touch, multitouch, release/cancel/blur, map fade, pocket atlas, "
          "shop, wild/trainer intros, capture, fainting, victory, defeat recovery and restart.")


if __name__ == "__main__":
    main()
