"""Play the compiled WASM client with real browser input and WebSockets."""
import base64
import hashlib
import io
import json
import os
import re
import secrets
import socket
import sqlite3
import subprocess
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from tempfile import TemporaryDirectory
from urllib.parse import parse_qs, urlencode, urlparse

import msgpack
from PIL import Image
from playwright.sync_api import sync_playwright


GOLD = (227, 175, 104)
LEAF = (135, 205, 151)
DISABLED = (15, 34, 42)
INK = (9, 27, 34)
PLATE = (21, 45, 54)
BUTTON = (35, 63, 70)
PRESSED = (19, 39, 46)


CLIENT_ID = "1234567890"
CLIENT_SECRET = "smoke-secret"


class FakeDiscord(ThreadingHTTPServer):
    """Discord's consent page, token endpoint and /users/@me, approving as `user`."""

    def __init__(self):
        super().__init__(("127.0.0.1", 0), FakeDiscordHandler)
        self.url = f"http://127.0.0.1:{self.server_address[1]}"
        self.user, self.codes, self.tokens = None, {}, {}
        threading.Thread(target=self.serve_forever, daemon=True).start()


class FakeDiscordHandler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def reply(self, status, body):
        raw = json.dumps(body).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def do_GET(self):
        url = urlparse(self.path)
        if url.path == "/oauth2/authorize":
            q = {k: v[0] for k, v in parse_qs(url.query).items()}
            assert q["client_id"] == CLIENT_ID and q["scope"] == "identify" and q["code_challenge_method"] == "S256"
            code = secrets.token_hex(8)
            self.server.codes[code] = (self.server.user, q["code_challenge"], q["redirect_uri"])
            self.send_response(302)
            self.send_header("Location", q["redirect_uri"] + "?" + urlencode({"code": code, "state": q["state"]}))
            self.end_headers()
        elif url.path == "/api/users/@me":
            user = self.server.tokens.get(self.headers.get("Authorization", "").removeprefix("Bearer "))
            self.reply(200 if user else 401, user or {"message": "401: Unauthorized"})
        else:
            self.reply(404, {})

    def do_POST(self):
        form = {k: v[0] for k, v in parse_qs(self.rfile.read(int(self.headers["Content-Length"])).decode()).items()}
        user, challenge, redirect = self.server.codes.pop(form.get("code"), (None, None, None))
        verifier = base64.urlsafe_b64encode(hashlib.sha256(form.get("code_verifier", "").encode()).digest()).rstrip(b"=").decode()
        auth = base64.b64encode(f"{CLIENT_ID}:{CLIENT_SECRET}".encode()).decode()
        if not user or verifier != challenge or form.get("redirect_uri") != redirect or self.headers.get("Authorization") != "Basic " + auth:
            return self.reply(400, {"error": "invalid_grant"})
        token = secrets.token_hex(16)
        self.server.tokens[token] = user
        self.reply(200, {"access_token": token, "token_type": "Bearer", "expires_in": 604800, "scope": "identify"})


DISCORD = None
SHOTS = set()


def free_addr():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return f"127.0.0.1:{s.getsockname()[1]}"


def import_save(db, player_id, save):
    """Replace a rider's save with the server's import command."""
    subprocess.run(["./build/lowtide", "import", "-player", str(player_id), "-db", str(db)],
                   input=json.dumps(save).encode(), check=True)


def export_save(db, player_id):
    out = subprocess.run(["./build/lowtide", "export", "-player", str(player_id), "-db", str(db)],
                         capture_output=True, check=True).stdout
    return json.loads(out)


def listening(line):
    """Whether a JSON log line is the server's startup event."""
    try:
        return json.loads(line).get("msg") == "Lowtide is listening"
    except ValueError:
        return False


def start(db, addr):
    env = dict(os.environ, PUBLIC_URL=f"http://{addr}", DISCORD_CLIENT_ID=CLIENT_ID,
               DISCORD_CLIENT_SECRET=CLIENT_SECRET, DISCORD_URL=DISCORD.url)
    child = subprocess.Popen(
        ["./build/lowtide", "-addr", addr, "-db", str(db), "-env", str(Path(db).parent / "absent.env")],
        stdout=subprocess.DEVNULL,
        stderr=subprocess.PIPE,
        text=True,
        env=env,
    )
    line = child.stderr.readline()
    if not listening(line):
        child.terminate()
        child.wait(timeout=10)
        raise RuntimeError(line or "Lowtide did not start")
    return child, f"http://{addr}"


def discord_user(n):
    return {"id": str(80351110224678900 + n), "username": f"rider{n}", "global_name": f"Smoke Rider {n}"}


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


def layout_report(sizes):
    sizes = [f"{w}x{h}" for w, h in sizes]
    out = subprocess.run(["go", "run", "./tools/layoutreport", *sizes], capture_output=True, check=True).stdout
    return json.loads(out)


def center(r):
    return (r["Min"]["X"] + r["Max"]["X"]) // 2, (r["Min"]["Y"] + r["Max"]["Y"]) // 2


def button_color(g, r, color, name):
    g.color(r["Min"]["X"] + 4, r["Min"]["Y"] + 4, color, name)


def interact_ready(g, r, name):
    """Wait for the overworld's controls to take actions with the Interact button drawn at r:
    gold when Interact has something in reach, and dimmed when it hasn't (see lowtideControls)."""
    wait(g.page, lambda: g.interact_drawn(r), name)


WORLD = 2  # protocol.World


class Game:
    users = 0

    def __init__(self, browser, mobile=True, scale=1):
        Game.users += 1
        self.user = discord_user(Game.users)
        size = {"width": 390, "height": 844} if mobile else {"width": 1280, "height": 800}
        self.page = browser.new_page(viewport=size, is_mobile=mobile, has_touch=mobile, device_scale_factor=scale)
        self.mobile = mobile
        self.cdp = self.page.context.new_cdp_session(self.page)
        self.incoming, self.outgoing, self.errors = [], [], []
        self.socket = None
        self.points = {}
        self.tap_id = 10
        self.page.on("pageerror", lambda exc: self.errors.append(str(exc)))
        self.page.on("websocket", self.watch)

    def watch(self, ws):
        self.socket = ws
        ws.on("framereceived", lambda raw: self.incoming.append(msgpack.unpackb(raw, raw=False)))
        ws.on("framesent", lambda raw: self.outgoing.append(msgpack.unpackb(raw, raw=False)))

    def sign_in(self, url, user=None, shot=None):
        """Sign in through the real sign-in page and the fake Discord consent page."""
        button = self.page.get_by_role("link", name="Sign in with Discord")
        button.wait_for(timeout=10_000)
        assert self.page.locator("canvas").count() == 0, "the game must not load before signing in"
        fetched = self.page.evaluate("performance.getEntriesByType('resource').map(r => r.name)")
        assert not any(".wasm" in r or "/game." in r or "boot." in r for r in fetched), fetched
        if shot:
            self.page.screenshot(path=f"build/{shot}.png")
        DISCORD.user = user or self.user
        self.incoming.clear()
        button.click()

    def launch(self, url, signed_in=False):
        self.page.goto(url)
        if not signed_in:
            shot = "login-mobile" if self.mobile else "login-desktop"
            self.sign_in(url, shot=None if Path(f"build/{shot}.png").exists() and shot in SHOTS else shot)
            SHOTS.add(shot)
        self.page.locator("canvas").wait_for(timeout=20_000)
        self.message(lambda m: m.get("Player") is not None, "initial rider", timeout=20)
        assert self.page.locator("button").count() == 0

    def message(self, pred, name, *, since=0, timeout=7):
        return wait(self.page, lambda: next((m for m in self.incoming[since:] if pred(m)), None), name, timeout)

    def patroller_ahead(self):
        """On a map with patrolling trainers, wait until one stands on the tile the rider faces.

        A trainer stays put while a rider faces it, so seeded riders facing a patrol's start
        just wait for the trainer to come home."""
        world = next((m for m in reversed(self.incoming) if m.get("Pos") and m.get("Kind") == WORLD), None)
        if not world or not any(m.get("NPCs") for m in self.incoming):
            return
        dx, dy = ((0, 1), (-1, 0), (1, 0), (0, -1))[world.get("Dir", 0)]
        ahead = (world["Pos"]["X"] + dx, world["Pos"]["Y"] + dy)
        npcs = {step[0] for m in self.incoming for step in m.get("NPCs") or ()}
        wait(self.page, lambda: any(self.npc(i) == ahead for i in npcs), "patrolling trainer ahead", timeout=30)

    def npc(self, i):
        """Where the server last placed patrolling NPC i of the rider's map, or None."""
        for m in reversed(self.incoming):
            for step in m.get("NPCs") or ():
                if step[0] == i:
                    return step[1], step[2]
        return None

    def player(self, pred, *, since=0):
        return self.message(lambda m: m.get("Player") and pred(m["Player"]), "rider state", since=since)["Player"]

    def layout(self):
        """The UI's size and scale on the page, as internal/client's uiSize and fitCanvas."""
        w, h = self.page.viewport_size.values()
        if w > h:
            lw, lh = (425, 425 * h // w) if w * 240 < 425 * h else (w * 240 // h, 240)
        else:
            lw, lh = (340 * w // h, 340) if h * 240 < 340 * w else (240, h * 240 // w)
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

    def landscape_shot(self, name):
        """Save the current screen turned to landscape, then turn back without reloading."""
        size = self.page.viewport_size
        self.page.set_viewport_size({"width": size["height"], "height": size["width"]})
        self.page.wait_for_timeout(400)
        self.shot(name)
        self.page.set_viewport_size(size)
        self.page.wait_for_timeout(400)

    def pixel(self, x, y):
        img = self.shot()
        k = img.width / self.page.viewport_size["width"]
        px, py = self.xy(x, y)
        return img.getpixel((round(px * k), round(py * k)))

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
        b = self.report()["starters"][i]
        self.color(b["Min"]["X"] + 6, b["Min"]["Y"] + 6, GOLD, "starter card rendered")
        self.tap(*center(b))
        p = self.player(lambda p: p.get("Party") and p["Party"][0]["Species"] == i)
        self.start_exploring()
        return p

    def journey(self):
        """Whether the journey screen after the starter choice shows: "animating" while its
        cards fade in, "complete" once they all show, or ""; see lowtideControls."""
        return self.controls().get("Journey") or ""

    def start_exploring(self):
        """Leave the journey screen that follows the starter choice by Start exploring."""
        wait(self.page, self.journey, "the journey screen")
        start = self.report()["startExploring"]
        button_color(self, start, GOLD, "Start exploring")
        self.tap(*center(start))
        wait(self.page, lambda: not self.journey(), "the journey screen closed")

    def pad(self, direction):
        r = self.report()
        return center(r["arrows"][r["directions"].index(direction)])

    def pad_face(self, direction):
        """A point on the D-pad arm's face, clear of its arrow."""
        r = self.report()
        arm = r["arrows"][r["directions"].index(direction)]
        return arm["Min"]["X"] + 3, arm["Min"]["Y"] + 3

    def interact(self):
        """Tap Interact once it lights up for something in reach, as a player would."""
        interact = self.report()["interact"]
        wait(self.page, lambda: self.controls()["Interact"] and self.interact_drawn(interact), "Interact has something in reach")
        self.tap(*center(interact))

    LAYOUTS = {}

    def report(self):
        """The layout report at the current viewport; see tools/layoutreport."""
        key = "{width}x{height}".format(**self.page.viewport_size)
        if key not in Game.LAYOUTS:
            Game.LAYOUTS[key] = layout_report([tuple(map(int, key.split("x")))])[key]
        return Game.LAYOUTS[key]

    def prompt(self, label):
        """A trainer prompt's answer button at the current viewport."""
        return self.report()["prompt"]["Challenge" if label == "Rematch" else label]

    def switch_to(self, slot, name="monster selection"):
        """Wait for the battle's monster selection and choose the party slot's card."""
        card = self.report()["switch"][slot]
        self.read_until(lambda: self.pixel(card["Min"]["X"] + 4, card["Min"]["Y"] + 4) == BUTTON, name)
        self.tap(*center(card))

    def offer(self, since=0):
        """The battle offer a trainer made when talked to."""
        return self.message(lambda m: (m.get("Result") or {}).get("Offer"), "battle offer", since=since)["Result"]["Offer"]

    def challenge(self, rematch=False):
        """Interact with the trainer ahead, then accept the challenge once the prompt is armed."""
        self.patroller_ahead()
        since = len(self.incoming)
        self.interact()
        offer = self.offer(since)
        assert not offer.get("Reason") and bool(offer.get("Rematch")) == rematch, offer
        label = "Rematch" if rematch else "Challenge"
        button_color(self, self.prompt(label), GOLD, f"challenge prompt focuses {label}")
        assert not any(m.get("Player", {}).get("Battle") for m in self.incoming[since:]), "talking started a battle"
        self.page.wait_for_timeout(500)
        self.tap(*center(self.prompt(label)))
        return offer

    @property
    def MENU(self):
        """Menu destinations' centres at the current viewport; see tools/layoutreport."""
        return {k: center(v) for k, v in self.report()["mainMenu"].items()}

    @property
    def SETTINGS(self):
        """Settings rows' centres at the current viewport."""
        return {k: center(v) for k, v in self.report()["settingsRows"].items()}

    def open_menu(self, label=None):
        """Open the toolbar's Menu, then optionally one of its destinations (portrait only)."""
        r = self.report()
        self.tap(*center(r["menuButton"]))
        if label:
            button_color(self, r["mainMenu"]["Monsters caught"], BUTTON, "main menu")
            self.tap(*center(r["mainMenu"][label]))

    def open_settings(self, row=None):
        """Open Settings with the top bar's gear, then optionally one of its rows (portrait only)."""
        r = self.report()
        self.tap(*center(r["settings"]))
        if row:
            button_color(self, r["settingsRows"]["Sound"], BUTTON, "settings panel")
            self.tap(*center(r["settingsRows"][row]))

    def move_until(self, dir_, pred, where, *, or_battle=False):
        since = len(self.incoming)
        pid = self.next_touch()
        self.down(*self.pad(dir_), pid)
        try:
            return self.message(lambda m: m.get("Pos") and pred(m["Pos"]) or
                                or_battle and (m.get("Player") or {}).get("Battle"), where, since=since)
        finally:
            self.up(pid)

    def controls(self):
        """Whether the overworld's controls take actions (Working) and whether Interact has
        anything in reach (Interact); see lowtideControls."""
        raw = self.page.evaluate("window.lowtideControls ? lowtideControls() : null")
        return json.loads(raw) if raw else {"Working": False, "Interact": False}

    def rider_box(self, rider=None):
        """Where tapping a rider within five steps in the world opens them: the first one, or
        the one with ID rider, less any side a later rider's box covers (the later one takes
        the tap); see lowtideControls' Riders."""
        def found():
            taps = self.controls().get("Riders") or []
            for i, t in enumerate(taps):
                if rider is not None and t["ID"] != rider:
                    continue
                box = {"Min": dict(t["Box"]["Min"]), "Max": dict(t["Box"]["Max"])}
                for later in taps[i + 1:]:
                    o = later["Box"]
                    if o["Min"]["Y"] >= box["Max"]["Y"] or o["Max"]["Y"] <= box["Min"]["Y"]:
                        continue
                    if box["Min"]["X"] < o["Min"]["X"] < box["Max"]["X"]:
                        box["Max"]["X"] = o["Min"]["X"]
                    elif box["Min"]["X"] < o["Max"]["X"] < box["Max"]["X"]:
                        box["Min"]["X"] = o["Max"]["X"]
                    elif o["Min"]["X"] <= box["Min"]["X"] and o["Max"]["X"] >= box["Max"]["X"]:
                        box["Max"]["X"] = box["Min"]["X"]
                if box["Max"]["X"] - box["Min"]["X"] >= 4:
                    return box
            return None
        return wait(self.page, found, f"rider {rider} to tap in the world")

    def tap_rider(self, rider=None):
        """Tap a nearby rider in the world, which opens their rider panel."""
        self.tap(*center(self.rider_box(rider)))

    def interact_drawn(self, r):
        """Whether the controls take actions and the Interact button at r shows it: gold when
        Interact has something in reach, dimmed when it hasn't."""
        c = self.controls()
        return c["Working"] and self.pixel(r["Min"]["X"] + 4, r["Min"]["Y"] + 4) == (GOLD if c["Interact"] else DISABLED)

    def can_interact(self):
        """Wait until the overworld's controls take actions."""
        interact = self.report()["interact"]
        self.read_until(lambda: self.interact_drawn(interact), "overworld controls enabled")

    def dialogue(self):
        """The battle message on screen and whether it waits for Continue; see lowtideDialogue."""
        raw = self.page.evaluate("window.lowtideDialogue ? lowtideDialogue() : null")
        return json.loads(raw) if raw else {"Text": "", "Waiting": False, "Armed": False, "Steps": 0, "Reads": 0, "Read": 0}

    def press_continue(self):
        """Press the Continue button: a tap on phones, a click on desktops."""
        self.tap(*center(self.report()["continue"]))

    def read_on(self, name="battle messages read", until=None, timeout=30):
        """Press Continue once for each battle message as it waits, until the presentation
        ends or until(report) holds for the lowtideDialogue report, and return the messages read."""
        texts, end = [], time.monotonic() + timeout
        while True:
            d = self.dialogue()
            if until(d) if until else d["Steps"] == 0:
                break
            assert time.monotonic() < end, f"Timed out: {name} after {texts}"
            if d["Waiting"] and d["Armed"]:
                texts.append(d["Text"])
                self.press_continue()
                wait(self.page, lambda: self.dialogue()["Read"] > d["Read"], f"Continue reads {d['Text']!r}")
            else:
                self.page.wait_for_timeout(30)
        return texts

    def can_attack(self):
        move = self.report()["moves"][0]
        self.read_until(lambda: self.pixel(move["Min"]["X"] + 4, move["Min"]["Y"] + 4) == GOLD, "battle controls enabled")

    def read_until(self, pred, name, timeout=30):
        """Wait for pred(), first reading any battle messages with one Continue each, as a
        player does before the battle menu or the overworld comes back."""
        self.read_on(name, until=lambda d: d["Steps"] == 0 and pred(), timeout=timeout)

    def bump(self):
        """Tap the first battle move (or Bag item)."""
        self.tap(*center(self.report()["moves"][0]))


def multiplayer(browser, url):
    a, b = Game(browser), Game(browser, mobile=False)
    from movement_smoke import SOCKET_DELAY
    b.page.add_init_script(f"({SOCKET_DELAY})({{rtt: 100, jitter: 35}})")
    map_requests = []
    a.page.on("request", lambda r: map_requests.append(r.url) if "/maps/" in r.url or "/atlas" in r.url else None)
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
    header_tooltip(b)
    # The LPC overworld is far richer than a flat fill; also check the rider's walk-cycle sheets loaded.
    scene = a.shot().crop((*a.xy(10, 40), *a.xy(230, a.h - 200)))
    assert len(scene.getcolors(1 << 16) or range(1 << 16)) > 300, "overworld artwork missing"
    assert any(re.search(r"/assets/[0-9a-f]+/person-", r) for r in a.page.evaluate("performance.getEntriesByType('resource').map(r => r.name)"))

    a.page.bring_to_front()
    a.can_interact()
    since = len(a.incoming)
    a.tap(*a.report()["onlineTop"].values())  # The top bar's online count opens the same list.
    a.message(lambda m: len(m.get("Riders", [])) == 2, "online list from the top bar", since=since)
    a.shot("online-mobile")
    a.landscape_shot("online-landscape")
    a.tap(*center(a.report()["back"]))  # Back from a directory opened in the overworld returns there.
    a.can_interact()
    a.tap_rider(two["ID"])  # Tapping the nearby rider in the world
    a.message(lambda m: m["Kind"] == 8 and m["Profile"]["ID"] == two["ID"], "rider interaction")
    a.tap(*center(a.report()["riderMenu"]["View trainer profile"]))
    a.message(lambda m: m["Kind"] == 9 and m["Profile"]["Caught"] == 1, "trainer profile")
    a.shot("profile-mobile")
    a.landscape_shot("profile-landscape")
    a.tap(*center(a.report()["back"]))
    a.tap(*center(a.report()["riderMenu"]["Offer to Duel"]))
    b.message(lambda m: m.get("Challenge", {}).get("Rider", {}).get("ID") == one["ID"], "duel invite")
    b.page.bring_to_front()
    button_color(b, b.report()["invite"][0], GOLD, "accept duel button drawn")
    b.tap(*center(b.report()["invite"][0]))
    a.player(lambda p: p.get("Battle", {}).get("Duel") if p.get("Battle") else False)
    a.page.bring_to_front()
    a.can_attack()
    a.shot("duel-mobile")
    a.landscape_shot("duel-invite-landscape")
    a.tap(*center(a.report()["moves"][0]))
    a.player(lambda p: p.get("Battle", {}).get("Waiting") if p.get("Battle") else False)
    b.page.bring_to_front()
    button_color(b, b.report()["moves"][0], GOLD, "desktop move enabled")
    b.tap(*center(b.report()["moves"][0]))
    a.message(lambda m: m.get("Result", {}).get("Beats"), "both duel moves resolved")
    a.page.bring_to_front()
    a.read_on("duel turn")
    a.can_attack()
    # Forfeit via the battle menu: a duel's three tabs (Move, Swap, Forfeit) sit where the
    # report's Move, Bag and Swap do.
    a.tap(*center(a.report()["tabs"]["Swap"]))
    a.message(lambda m: m.get("Result", {}).get("Duel", {}).get("Result") == -1, "forfeit summary")
    a.read_on("forfeit")
    a.color(17, a.h-20, GOLD, "duel results screen with Rematch")
    b.message(lambda m: m.get("Result", {}).get("Duel", {}).get("Result") == 1, "winner summary")
    a.tap(193, a.h-28)  # Done
    b.page.bring_to_front()
    b.read_on("the turn and the win, read after the duel is over")
    b.page.keyboard.press("Escape")
    a.page.bring_to_front()
    a.can_interact()

    a.down(*a.pad("right"))
    a.color(*a.pad_face("right"), PRESSED, "visible pressed direction")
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
        wait(a.page, lambda: a.pixel(*a.pad_face("right")) != PRESSED, f"direction released after {event}")
        a.page.wait_for_timeout(155)
        before = len(a.outgoing)
        a.page.wait_for_timeout(350)
        assert not any(i[0] == 1 for i in a.outgoing[before:]), f"{event} kept moving"
        if a.points:
            a.up()
    a.shot("town-mobile")
    assert not a.page.evaluate("""performance.getEntriesByType('resource')
        .some(entry => new URL(entry.name).pathname.startsWith('/guide-images/'))"""), "guide images loaded in the game"

    assert not map_requests, "atlas data or artwork was loaded before opening it"
    atlas(a, b)
    assert {u.split("?")[0].rsplit("/", 1)[-1] for u in map_requests} == {"atlas.png", "atlas-icons.png"}, "maps are built into the client"

    # Walk west out of town and visually verify that the map swap has a black wipe.
    since = len(a.incoming)
    a.down(*a.pad("left"))
    crossed = a.message(lambda m: m.get("Pos", {}).get("Map") == 1, "map exit", since=since)
    assert crossed["Visits"] & 3 == 3
    wait(a.page, lambda: max(a.pixel(117, 52)) < 95, "map fade")
    a.up()
    a.can_interact()
    a.page.set_viewport_size({"width": 844, "height": 390})
    a.shot("town-landscape")
    a.page.set_viewport_size({"width": 390, "height": 844})
    a.can_interact()
    # This wider opening tolerates a queued touch step without getting stuck on a palm.
    a.move_until("left", lambda p: p["X"] <= 11, "route brush entrance")
    since = len(a.incoming)
    a.move_until("up", lambda p: p["Y"] <= 10, "inside route brush", or_battle=True)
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
    a.tap(*center(a.report()["mapButton"]))  # The top bar's map button
    a.color(15, 37, GOLD, "portrait atlas controls")

    chart_bottom = a.h - 121

    def chart_point(x, y, w, h):
        scale = min(202 / w, (chart_bottom - 75) / h)
        return (round(120 + (x - w / 2) * scale),
                round((61 + chart_bottom) / 2 + (y - h / 2) * scale))

    def title():
        return a.shot().crop((*a.xy(17, chart_bottom+9), *a.xy(180, chart_bottom+23))).tobytes()

    # Wait for the first regional draw, not just its buttons.
    del_mar = chart_point(112, 184, 224, 208)
    a.color(*del_mar, GOLD, "visited Del Mar marker")
    a.shot("atlas-region-mobile")
    initial = title()
    a.tap(*chart_point(186, 132, 224, 208))  # Key Largo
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
    a.tap(*chart_point(7.5*4, 9.5*4, 128, 96))
    wait(a.page, lambda: title() != initial, "local clinic landmark selectable")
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
    a.can_interact()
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


def seed_save(game, url, db, save):
    ctx = game.page.context
    DISCORD.user = game.user
    response = ctx.request.get(url+"/auth/discord/login")
    assert response.ok and response.url == url + "/", response.url
    token = next(c["value"] for c in ctx.cookies() if c["name"] == "lowtide_session")
    digest = hashlib.sha256(bytes.fromhex(token)).digest()
    with sqlite3.connect(db) as conn:
        player_id = conn.execute("SELECT player_id FROM sessions WHERE token_hash=?", (digest,)).fetchone()[0]
    import_save(db, player_id, save)


# Where riders talk across the counter to Del Mar's clerk and Key Largo's nurse.
DEL_MAR_SHOP_COUNTER = {"Map": 29, "X": 4, "Y": 3}
KEY_LARGO_CLINIC_COUNTER = {"Map": 30, "X": 6, "Y": 3}


def seed(game, url, db, mode):
    # Real SQLite save fixtures make knockouts and level-ups deterministic.
    ally = {"ID": 1, "Species": 0, "Level": 5, "XP": 125, "HP": 48, "PP": [25, 16, 0, 0]}
    foe = {"ID": 0, "Species": 9, "Level": 3, "HP": 1, "PP": [25, 20, 0, 0]}
    save = {"Party": [ally], "NextID": 2, "Bag": [5, 0, 3], "Money": 140,
            "Pos": {"Map": 1, "X": 17, "Y": 10}, "Dir": 3, "Turn": 1}
    if mode == "defeat":
        ally.update(HP=1, XP=0)
        # In front of Key Largo's old outdoor nurse: loading moves it across her counter.
        save["Respawn"], save["RespawnDir"] = {"Map": 2, "X": 4, "Y": 9}, 3
        foe.update(Level=50, HP=227, PP=[25, 0, 0, 0])
    if mode in ("shop", "shop-full"):
        save["Pos"] = DEL_MAR_SHOP_COUNTER
        if mode == "shop-full":
            save.update(Money=30, Bag=[99, 0, 3])
    if mode == "trainer":
        save["Party"].append(dict(ally, ID=2))
        save["NextID"] = 3
    if mode in ("victory", "defeat", "capture"):
        save["Battle"] = {"Wild": True, "Title": "Wild Pogo", "Foes": [foe],
                          "Log": ["Wild Pogo appeared!"]}
    seed_save(game, url, db, save)


def battles(browser, url, db):
    shop = layout_report([(390, 844)])["390x844"]["shopBuy"]
    for mode in ("shop", "trainer", "victory", "capture", "defeat"):
        a = Game(browser)
        seed(a, url, db, mode)
        a.launch(url, signed_in=True)
        if mode == "shop":
            a.can_interact()
            a.interact()
            a.message(lambda m: m.get("Result", {}).get("Panel") == "shop", "shop opened")
            for item, buy in enumerate(shop):
                # $140 buys anything but the $500 Buff Tonic and the $1,000 Cordial.
                button_color(a, buy, DISABLED if item >= 3 else GOLD, f"buy button {item} drawn")
            a.shot("shop-mobile")
            a.tap(*center(shop[1]))
            a.player(lambda p: p["Money"] == 70 and p["Bag"][1] == 1)
        elif mode == "trainer":
            a.can_interact()
            since = len(a.incoming)
            a.challenge()
            a.message(lambda m: m.get("Player", {}).get("Battle"), "trainer started", since=since)
            button_color(a, a.report()["continue"], GOLD, "trainer introduction waits for Continue")
            before = len(a.outgoing)
            a.bump()
            assert not any(i[0] == 4 for i in a.outgoing[before:])
            assert a.read_on("trainer introduction"), "the trainer's challenge is read first"
            a.can_attack()
            a.shot("battle-mobile")
            a.tap(*center(a.report()["tabs"]["Swap"]))
            since = len(a.incoming)
            a.switch_to(1, "swap list with the benched monster")
            a.message(lambda m: (m.get("Player") or {}).get("Battle", {}).get("Active") == 1, "swapped", since=since)
            a.read_on("swap messages")
            moves = a.report()["moves"]
            button_color(a, moves[1], GOLD, "moves menu after swapping")
            button_color(a, moves[0], GOLD, "first move enabled")
        elif mode == "capture":
            a.can_attack()
            cells = a.report()["bagCells"]
            a.tap(*center(a.report()["tabs"]["Bag"]))
            button_color(a, cells[0], GOLD, "snare button")
            a.shot("snare-mobile")
            a.tap(*center(cells[-1]))  # Item info, after the items
            a.color(9, 32, PLATE, "battle item descriptions panel")
            a.tap(*center(a.report()["back"]))  # Back to battle Bag
            button_color(a, cells[0], GOLD, "snare button after returning from item info")
            a.bump()
            res = a.message(lambda m: any(b["Kind"] == 5 for b in m.get("Result", {}).get("Beats", [])),
                            "resolved capture")
            beat = res["Result"]["Beats"][0]
            assert beat["Text"] == "You threw a Snare." and res["Player"]["Bag"][0] == 4
            wait(a.page, lambda: a.pixel(cells[0]["Min"]["X"] + 4, cells[0]["Min"]["Y"] + 4) != GOLD, "capture anticipation blocks battle actions")
            button_color(a, a.report()["continue"], GOLD, "capture outcome waits for Continue")
            a.shot("capture-mobile")
            a.read_on("capture messages")
            if beat["Value"] > 0:
                a.can_interact()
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
            last = final["Result"]["Text"] if mode == "victory" else "Your party fainted!"
            read = a.read_on(f"{mode} messages", until=lambda d: d["Waiting"] and d["Text"] == last)
            assert len(read) == len(beats), read
            if mode == "defeat":
                a.read_on("defeat", until=lambda d: d["Waiting"] and d["Text"].startswith("You woke up"))
                assert max(a.pixel(115, 65)) < 95, "the recovery is told on black"
            a.shot(f"{mode}-mobile")
            a.read_on(f"{mode} outcome")
            a.can_interact()
            if mode == "victory":
                assert final["Player"]["Party"][0]["Level"] == 6 and final["Player"]["Money"] == 157
            else:
                assert final["Player"]["Pos"] == KEY_LARGO_CLINIC_COUNTER and final["Player"]["Party"][0]["HP"] == 48
                assert final["Result"]["Text"].startswith("You woke up in the Key Largo Clinic. Nurse Coral healed your party."), final["Result"]["Text"]
        assert not a.errors, a.errors
        a.page.context.close()


def header_tooltip(g):
    """Hovering the top bar's gear with a mouse shows its tooltip; clicking it opens Settings."""
    w, h = g.page.viewport_size.values()
    l = layout_report([(w, h)])[f"{w}x{h}"]
    x, y = center(l["settings"])
    g.page.mouse.move(*g.xy(x, y))
    # The tooltip flips left of the pointer at the right edge; check its dark fill.
    g.color(x - 7, y + 14, INK, "gear tooltip on mouse hover")
    g.page.mouse.click(*g.xy(x, y))
    menu = l["menu"]
    g.color(menu["Min"]["X"] + 4, menu["Max"]["Y"] - 4, PLATE, "gear opens the Settings panel")
    for row in l["settingsRows"].values():
        button_color(g, row, BUTTON, "Settings row")
    g.page.mouse.move(*g.xy(x, h // 2))
    g.page.keyboard.press("Escape")  # Back to the overworld
    interact = l["interact"] if g.mobile else l["compact"]["interact"]  # Desktops hide the D-pad.
    interact_ready(g, interact, "overworld controls after Settings")


def crop(g, x0, y0, x1, y1):
    return g.shot().crop((*g.xy(x0, y0), *g.xy(x1, y1))).tobytes()


def same(g, x0, y0, x1, y1, ref, name):
    wait(g.page, lambda: crop(g, x0, y0, x1, y1) == ref, name)


def open_link(g, x, y, path, name):
    """Tap an in-game link; it must open a new tab and leave the game page connected."""
    marker = g.page.evaluate("window.smokeMarker = Math.random()")
    socket = g.socket
    with g.page.context.expect_page(timeout=10_000) as info:
        g.tap(x, y)
    tab = info.value
    tab.wait_for_load_state()
    assert tab.url == g.page.url.split("#")[0].rstrip("/") + path, (name, tab.url)
    assert g.page.evaluate("window.smokeMarker") == marker, f"{name}: the game page navigated or reloaded"
    assert g.socket is socket and not socket.is_closed(), f"{name}: the game's WebSocket closed"
    return tab


def still_online(g, name):
    """A server round trip from the original game page after another tab opened."""
    g.page.bring_to_front()
    since = len(g.incoming)
    g.tap(130, 12)  # The top bar's online count
    g.message(lambda m: m.get("Riders"), f"{name}: the game still talks to the server", since=since)
    g.tap(202, 46)


def settings(c):
    """Settings holds the preferences and Account; sound volume and mute, battle speed and
    battle text survive a reload."""
    c.can_interact()
    c.open_settings()
    c.color(60, 80, BUTTON, "settings rows")
    sound, speed, text = (13, 64, 227, 96), (13, 101, 227, 133), (13, 138, 227, 170)
    speaker = (215, 1, 236, 22)
    on, normal, manual, loud = crop(c, *sound), crop(c, *speed), crop(c, *text), crop(c, *speaker)
    assert c.page.evaluate("localStorage.getItem('lowtide-battle-text')") is None, "battle text starts manual"
    c.tap(*c.SETTINGS["Sound"])
    wait(c.page, lambda: crop(c, *sound) != on, "sound row shows 100%")
    louder = crop(c, *sound)
    same(c, *speaker, loud, "a volume step leaves the speaker unmuted")
    c.tap(215 + 10, 11)
    wait(c.page, lambda: crop(c, *speaker) != loud, "speaker shows muted")
    wait(c.page, lambda: crop(c, *sound) != louder, "sound row shows Muted (100%)")
    off, muted = crop(c, *sound), crop(c, *speaker)
    c.tap(*c.SETTINGS["Battle speed"])
    wait(c.page, lambda: crop(c, *speed) != normal, "battle speed shows 2x")
    fast = crop(c, *speed)
    c.tap(*c.SETTINGS["Battle text"])
    wait(c.page, lambda: crop(c, *text) != manual, "battle text shows Auto")
    auto = crop(c, *text)
    prefs = c.page.evaluate("['volume', 'sound', 'speed', 'battle-text'].map(k => localStorage.getItem('lowtide-' + k))")
    assert prefs == ["100", "off", "2x", "auto"], prefs
    c.page.reload()
    c.page.locator("canvas").wait_for(timeout=20_000)
    c.can_interact()
    same(c, *speaker, muted, "mute survives a reload")
    c.open_settings()
    same(c, *sound, off, "Sound stays Muted (100%) after a reload")
    same(c, *speed, fast, "2x battle speed survives a reload")
    same(c, *text, auto, "auto battle text survives a reload")
    c.tap(215 + 10, 11)
    same(c, *sound, louder, "unmuting keeps 100%")
    for _ in range(4):  # 100% steps through Off, 25% and 50% back to 75%.
        c.tap(*c.SETTINGS["Sound"])
        c.page.wait_for_timeout(100)
    c.tap(*c.SETTINGS["Battle speed"])
    c.tap(*c.SETTINGS["Battle text"])
    same(c, *sound, on, "sound back to 75%")
    same(c, *speaker, loud, "speaker back on")
    same(c, *speed, normal, "battle speed back to 1x")
    same(c, *text, manual, "battle text back to manual")
    rows = crop(c, 13, 64, 227, 281)

    # Back returns to the parent menu, not straight to the overworld.
    c.tap(*c.SETTINGS["Account"])
    c.color(30, c.h-58, GOLD, "Log out button")
    c.tap(202, 46)
    same(c, 13, 64, 227, 281, rows, "Account goes back to Settings")
    c.tap(*c.SETTINGS["Appearance"])
    wait(c.page, lambda: crop(c, 13, 64, 227, 281) != rows, "Appearance opened")
    c.page.keyboard.press("Escape")
    same(c, 13, 64, 227, 281, rows, "Appearance goes back to Settings")
    c.page.keyboard.press("Escape")
    c.can_interact()

    c.open_menu()
    c.color(60, 78, BUTTON, "main menu")
    c.page.wait_for_timeout(300)
    c.shot("menu-mobile")
    grid = crop(c, 13, 64, 227, 156)
    for label in ("Monsters caught", "Duels", "Guide"):  # Moves waits for a lesson; see content_smoke
        since = len(c.incoming)
        c.tap(*c.MENU[label])
        if label == "Duels":
            c.message(lambda m: m.get("Records"), "battle record from the main menu", since=since)
        wait(c.page, lambda: crop(c, 13, 64, 227, 156) != grid, f"{label} opened from the main menu")
        c.tap(202, 46)
        same(c, 13, 64, 227, 156, grid, f"{label} goes back to the main menu")
    c.tap(202, 46)
    c.can_interact()


def accounts(browser, url):
    """Log out from the Account menu, play as someone else, then resume the first rider."""
    c = Game(browser)
    c.launch(url)
    c.starter(1)
    first = c.player(lambda p: len(p["Party"] or []) == 1)
    settings(c)
    c.open_menu("Guide")
    c.page.wait_for_timeout(400)
    c.shot("guide-mobile")
    c.tap(202, 46)
    c.open_menu("Settings")
    c.page.wait_for_timeout(300)
    c.shot("settings-mobile")
    c.tap(*c.SETTINGS["Account"])
    c.color(30, c.h-58, GOLD, "Log out button")
    c.shot("account-mobile")
    c.tap(120, c.h-58)
    other = discord_user(99)
    c.sign_in(url, user=other)
    c.page.locator("canvas").wait_for(timeout=20_000)
    p = c.player(lambda p: True)
    assert p["ID"] != first["ID"] and not p["Party"] and p["Name"] == other["global_name"], p
    c.page.context.clear_cookies()
    c.page.goto(url)
    c.sign_in(url)
    c.page.locator("canvas").wait_for(timeout=20_000)
    p = c.player(lambda p: True)
    assert p["ID"] == first["ID"] and p["Party"] == first["Party"] and p["Pos"] == first["Pos"], p
    c.can_interact()
    c.open_settings("Account")
    c.color(30, c.h-58, GOLD, "Log out button")
    # In-game links open new tabs, so the game keeps its session and connection.
    credits = open_link(c, 120, c.h-91, "/credits", "Artwork credits")
    text = credits.locator("main").inner_text()
    assert "Artwork credits" in text and "bluecarrot16" in text and "CC-BY-SA" in text, text[:200]
    external = credits.locator('a[href^="http"]')
    assert external.count() > 10 and credits.locator('a[href^="http"]:not([target="_blank"])').count() == 0
    assert credits.locator('a[href^="http"][target="_blank"]:not([rel~="noopener"])').count() == 0
    credits.close()
    c.color(30, c.h-58, GOLD, "Account stays open after the credits tab")
    c.tap(202, 46)  # Back to Settings
    c.tap(202, 46)  # Back to the overworld
    c.can_interact()
    still_online(c, "after the credits tab")
    c.open_menu("Guide")
    guide = open_link(c, 130, 46, "/docs", "How to play")
    docs(guide)
    guide.screenshot(path="build/docs-mobile.png")
    guide.close()
    c.tap(202, 46)  # Back to the main menu
    c.tap(202, 46)  # Back to the overworld
    c.can_interact()
    still_online(c, "after the guide tab")
    assert not c.errors, c.errors
    c.page.context.close()
    # The credits and guide pages are public, and the sign-in page links to them.
    guest = browser.new_page()
    guest.goto(url + "/credits")
    assert "Universal LPC" in guest.locator("main").inner_text()
    guest.goto(url + "/docs")
    docs(guest)
    guest.goto(url)
    guest.get_by_role("link", name="Artwork Credits", exact=True).wait_for()
    for name in ("GitHub", "Source Code on GitHub"):
        github = guest.get_by_role("link", name=name, exact=True)
        assert github.get_attribute("href") == "https://github.com/jrgp/lowtide", name
        assert github.get_attribute("target") == "_blank" and "noopener" in github.get_attribute("rel"), name
    guest.get_by_role("link", name="Gameplay Documentation").first.click()
    guest.wait_for_url(url + "/docs")
    guest.context.close()


def docs(page):
    """The player guide has the controls and every monster, with their sprites."""
    text = page.locator("main").inner_text()
    assert "How to play Lowtide" in text and "Arrow keys or WASD" in text and "Learnsets" in text, text[:200]
    assert "Self-hosting" not in text and "The public server is" not in text, "the guide is for players"
    sprites = page.locator('main img[src^="/assets/beast-"]')
    assert sprites.count() == 92, sprites.count()
    for i in range(sprites.count()):
        sprites.nth(i).scroll_into_view_if_needed()
    wait(page, lambda: page.evaluate("""[...document.querySelectorAll('img[src^="/assets/beast-"]')]
         .every(i => i.complete && i.naturalWidth > 0)"""), "monster sprites")


def main():
    global DISCORD
    Path("build").mkdir(exist_ok=True)
    DISCORD = FakeDiscord()
    with TemporaryDirectory() as tmp, sync_playwright() as pw:
        db = Path(tmp) / "game.db"
        child, url = start(db, free_addr())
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
            accounts(browser, url)
        finally:
            stop(child)
    print("Passed: real WASM canvas, keyboard, held touch, multitouch, release/cancel/blur, map fade, pocket atlas, "
          "shop, wild/trainer intros, capture, fainting, victory, defeat recovery read with Continue, restart, Discord sign-in, "
          "Settings, persisted sound, battle speed and battle text, Back to parent menus, Menu destinations, in-game links "
          "in new tabs with the game still connected, logout and switching accounts.")


if __name__ == "__main__":
    main()
