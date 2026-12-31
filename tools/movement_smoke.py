"""Time held touch movement against the compiled game, with WebSocket delay in both directions."""
import base64
import io
import os
import socket
import statistics
import sys
import time
from pathlib import Path
from tempfile import TemporaryDirectory

import msgpack
from PIL import Image, ImageChops
from playwright.sync_api import sync_playwright

import browser_smoke as smoke
from screenshots import place


SOCKET_DELAY = """
({rtt, jitter}) => {
    const Native = window.WebSocket;
    window.frameTimes = [];
    requestAnimationFrame(function tick(t) {
        if (window.frameTimes.length < 4000) window.frameTimes.push(t);
        requestAnimationFrame(tick);
    });
    window.touchTimes = [];
    for (const type of ["touchstart", "touchend"]) {
        addEventListener(type, () => window.touchTimes.push([type, performance.now()]), true);
    }
    window.WebSocket = class extends Native {
        constructor(url, ...args) {
            super(url, ...args);
            window.gameSocket = this;
            let incoming = 0, index = 0;
            super.addEventListener("message", event => {
                if (!this.forwarding && (rtt || jitter)) {
                    event.stopImmediatePropagation();
                    incoming = this.delay(incoming, index++);
                    setTimeout(() => {
                        if (this.readyState !== Native.OPEN) return;
                        this.forwarding = true;
                        this.dispatchEvent(new MessageEvent("message", {data: event.data}));
                        this.forwarding = false;
                    }, incoming - performance.now());
                }
            });
        }
        delay(last, index) {
            const variation = [0, 1, -1, .5, -.5][index % 5] * jitter;
            return Math.max(last + 1, performance.now() + Math.max(0, rtt / 2 + variation));
        }
        send(data) {
            if (!rtt && !jitter && !window.extraSend) return super.send(data);
            this.outgoing = this.delay(this.outgoing || 0, this.sent || 0) + (window.extraSend || 0);
            this.sent = (this.sent || 0) + 1;
            setTimeout(() => {
                if (this.readyState === Native.OPEN) super.send(data);
            }, this.outgoing - performance.now());
        }
    };
}
"""


def intervals(samples):
    return [b - a for a, b in zip(samples, samples[1:])]


def report(values):
    return f"{statistics.median(values):.0f}/{sorted(values)[int(.95*(len(values)-1))]:.0f}/{max(values):.0f}"


def launch(browser, url, db, pos, rtt, jitter):
    g = smoke.Game(browser)
    g.page.add_init_script(f"({SOCKET_DELAY})({{rtt: {rtt}, jitter: {jitter}}})")
    place(g, url, db, ("movement", *pos))
    return g


def run(browser, url, db, rtt, jitter, baseline):
    g = launch(browser, url, db, (0, 5, 11, 2), rtt, jitter)
    g.launch(url, signed_in=True)
    g.can_interact()
    sent, received = [], []

    def observe(ws):
        ws.on("framesent", lambda raw: sent.append((time.monotonic(), msgpack.unpackb(raw, raw=False))))
        ws.on("framereceived", lambda raw: received.append((time.monotonic(), msgpack.unpackb(raw, raw=False))))

    g.page.on("websocket", observe)
    g.page.reload()
    g.can_interact()
    cycle = g.page.evaluate("performance.now()")
    g.down(*g.pad("right"))
    g.message(lambda m: m.get("Pos", {}).get("X", 0) >= 19, "14 authoritative steps", timeout=12)
    g.up()
    g.page.wait_for_timeout(160 + rtt)
    released = len(sent)
    g.page.wait_for_timeout(350)
    moves = [(t, m) for t, m in sent if m[0] == 1]
    steps = []
    x = 5
    for t, m in received:
        p = m.get("Pos", {})
        if p.get("Map") == 0 and p["X"] > x:
            assert p["X"] == x + 1, p
            x = p["X"]
            steps.append(t)
    updates = [t for t, _ in moves]
    frame_times = [t for t in g.page.evaluate("window.frameTimes") if t >= cycle][:round((steps[-1]-steps[0])*60)]
    ms = lambda times: [d*1000 for d in intervals(times)]
    print(f"{rtt:3}ms ±{jitter:2}: {len(moves)} requests, {len(steps)} steps; "
          f"send {report(ms(updates))}, authority {report(ms(steps))}, "
          f"rAF {report(intervals(frame_times))} ms (median/p95/max)", flush=True)
    if not baseline:
        acks = [m["Move"] for _, m in received if m.get("Move")]
        assert acks[-1]["Seq"] == moves[-1][1][3], acks[-3:]
        assert acks[-1]["Rejected"] == 0
        assert len(steps) == len(moves), (steps, moves, acks)
        assert statistics.median(ms(steps)) < 175
        assert not any(m[0] == 1 for _, m in sent[released:]), "continued moving after release"
        print(f"            server receipt-to-process {report([m['ServerUS']/1000 for m in acks])} ms", flush=True)
    assert not g.errors, g.errors
    g.page.context.close()


def interruption(browser, url, db):
    g = launch(browser, url, db, (0, 14, 11, 2), 0, 0)
    g.launch(url, signed_in=True)
    g.can_interact()
    initial = g.incoming[0]["Player"]["Pos"]
    crop = (*g.xy(16, 48), *g.xy(223, 210))
    before = g.shot().crop(crop)
    g.page.evaluate("window.extraSend = 900")
    g.down(*g.pad("right"))
    smoke.wait(g.page, lambda: ImageChops.difference(before, g.shot().crop(crop)).getbbox(),
               "camera moved before sending anything", timeout=.8)
    assert not g.outgoing, g.outgoing
    reconnect = len(g.incoming)
    g.page.evaluate("window.gameSocket.close(4000, 'test interruption')")
    g.player(lambda p: p["Pos"] == initial, since=reconnect)
    g.can_interact()
    g.up()
    assert not g.outgoing, "a held touch must not send stale movement after reconnect"
    g.page.evaluate("window.extraSend = 0")
    g.move_until("right", lambda p: p["X"] == initial["X"] + 1, "movement resumes")
    assert [op for op in g.outgoing if op[0] == 1][0][3] == 1
    assert not g.errors, g.errors
    g.page.context.close()


def transition(browser, url, db):
    """Walk north out of Del Mar onto Orange Grove and back, checking the fade and the kept road offset."""
    g = launch(browser, url, db, (0, 20, 3, 3), 100, 25)
    g.launch(url, signed_in=True)
    g.can_interact()
    frames = []
    g.cdp.on("Page.screencastFrame", frames.append)
    for hold, there, arrival in [("up", 15, {"Map": 15, "X": 15, "Y": 30}), ("down", 0, {"Map": 0, "X": 20, "Y": 1})]:
        since = len(g.incoming)
        # Check every frame drawn from the start of the walk: with latency the fade can finish
        # before the reply is read, and it is dark for less time than a screenshot takes.
        frames.clear()
        g.cdp.send("Page.startScreencast", {"format": "jpeg", "quality": 90})
        g.down(*g.pad(hold))
        crossed, faded, seen, deadline = None, False, 0, time.monotonic() + 10
        while not (crossed and faded) and time.monotonic() < deadline:
            g.page.wait_for_timeout(20)
            while seen < len(frames):
                frame, seen = frames[seen], seen + 1
                g.cdp.send("Page.screencastFrameAck", {"sessionId": frame["sessionId"]})
                img = Image.open(io.BytesIO(base64.b64decode(frame["data"]))).convert("RGB")
                k = img.width / g.page.viewport_size["width"]
                faded = faded or sum(max(img.getpixel(tuple(round(k*v) for v in g.xy(x, y))))
                                     for x, y in [(40, 80), (120, 140), (200, 200)]) < 210
            crossed = crossed or next((m for m in g.incoming[since:] if m.get("Pos", {}).get("Map") == there), None)
        g.cdp.send("Page.stopScreencast")
        assert crossed and faded, f"walking {hold} to map {there}: crossed={crossed} faded={faded}"
        assert crossed["Pos"] == arrival and crossed["Reset"], crossed
        g.up()
        g.page.wait_for_timeout(400)
        g.can_interact()
    assert not g.errors, g.errors
    g.page.context.close()


def collision(browser, url, db):
    # The shopkeeper stands behind Del Mar's shop counter; outside, the shop's wall is solid.
    for start, pos, who in [((29, 4, 3, 2), {"Map": 29, "X": 4, "Y": 3}, "counter"),
                            ((0, 12, 11, 2), {"Map": 0, "X": 13, "Y": 10}, "wall")]:
        g = launch(browser, url, db, start, 100, 25)
        g.launch(url, signed_in=True)
        g.can_interact()
        if who == "wall":
            since = len(g.incoming)
            g.tap(*g.pad("up"))
            g.message(lambda m: m.get("Pos", {}).get("Y") == 10, "below the shop's wall", since=since)
            # Arrive facing the doorstep, so pressing up is a turn the server must answer.
            # Tapped just after the last step ended, right must take one step, not walk on
            # onto the doorstep and, holding up, into the shop.
            since, touches = len(g.incoming), len(g.page.evaluate("touchTimes"))
            g.tap(*g.pad("right"))
            g.message(lambda m: m.get("Pos") == pos, "next to the wall, beside the doorstep", since=since)
            (_, pressed), (_, released) = g.page.evaluate("touchTimes")[touches:touches+2]
        since = len(g.incoming)
        g.down(*g.pad("up"))
        m = g.message(lambda m: m.get("Move") and m["Dir"] == 3, f"blocked by {who}", since=since)
        if who == "wall":
            moves = [op[1] for op in g.outgoing if op[0] == 1]
            assert moves == [3, 2, 3], f"a {released - pressed:.0f} ms tap moved {moves} (down, left, right, up)"
        assert m["Pos"] == pos and m["Move"]["Rejected"] > 0, m
        g.up()
        assert not g.errors, g.errors
        g.page.context.close()


def diagnostics(browser, url, db):
    g = launch(browser, url, db, (0, 14, 11, 2), 100, 0)
    g.launch(url, signed_in=True)
    g.can_interact()
    assert not g.outgoing, "diagnostics must be off by default"
    g.open_settings("Account")
    smoke.button_color(g, g.report()["accountDiagnostics"], smoke.BUTTON, "diagnostics toggle rendered")
    g.tap(*smoke.center(g.report()["accountDiagnostics"]))
    g.tap(*smoke.center(g.report()["back"]))  # Back to Settings
    g.tap(*smoke.center(g.report()["back"]))  # Back to overworld
    g.can_interact()
    g.message(lambda m: m.get("ProbeID"), "diagnostic RTT reply")
    g.page.wait_for_timeout(1150)
    g.shot("movement-diagnostics")
    assert not g.errors, g.errors
    g.page.context.close()


def main():
    smoke.DISCORD = smoke.FakeDiscord()
    try:
        with TemporaryDirectory() as tmp, sync_playwright() as pw:
            db = Path(tmp) / "game.db"
            host = os.environ.get("LOWTIDE_SMOKE_HOST", "127.0.0.1")
            with socket.socket() as sock:
                sock.bind((host, 0))
                addr = f"{host}:{sock.getsockname()[1]}"
            child, url = smoke.start(db, addr)
            try:
                browser = pw.chromium.launch()
                for rtt, jitter in [(0, 0), (50, 0), (100, 0), (200, 0), (100, 35)]:
                    run(browser, url, db, rtt, jitter, "--baseline" in sys.argv)
                if "--baseline" not in sys.argv:
                    interruption(browser, url, db)
                    transition(browser, url, db)
                    collision(browser, url, db)
                    diagnostics(browser, url, db)
                    print("Passed: prediction before send, reconnect, north/south map transitions, walls, NPCs and diagnostics toggle.")
            finally:
                smoke.stop(child)
    finally:
        smoke.DISCORD.shutdown()
        smoke.DISCORD.server_close()


if __name__ == "__main__":
    main()
