"""Browser performance benchmark for comparing Lowtide builds; see docs/performance.md.

Every measurement is taken in the page (rAF timestamps, Resource Timing, a WebSocket and
WebGL wrapper) or through the Chrome DevTools Protocol, so the same script measures any
release without client changes. Run it once per build, then compare the JSON files:

    python tools/perf_bench.py --root /path/to/worktree --label v0.0.12 --out build/perf/base.json
    python tools/perf_bench.py --compare build/perf/base.json build/perf/head.json
"""
import argparse
import gzip
import hashlib
import json
import os
import platform
import random
import sqlite3
import statistics
import subprocess
import sys
import time
from collections import deque
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import browser_smoke as smoke  # noqa: E402
import msgpack  # noqa: E402
from playwright.sync_api import sync_playwright  # noqa: E402

REPO = Path(__file__).resolve().parent.parent
MOVE, TALK, FLEE, TRAVEL, PROBE = 1, 3, 7, 29, 17
DOWN, LEFT, RIGHT, UP = range(4)
DX, DY = (0, -1, 1, 0), (1, 0, 0, -1)
WALKABLE = {0, 1, 2, 4, 10, 11, 12, 14, 15, 16, 19, 20, 21, 22, 23}
BRUSH = 4
START = {"Map": 0, "X": 6, "Y": 12}
# Chrome DevTools-style network profiles; throughput is in bytes per second.
PROFILES = {
    "local": None,
    "4g": {"latency": 150, "downloadThroughput": 9_000_000 / 8, "uploadThroughput": 1_500_000 / 8},
    "3g": {"latency": 562.5, "downloadThroughput": 1_600_000 * .9 / 8, "uploadThroughput": 750_000 * .9 / 8},
}

# Installed before any page script: frame clock, game callback timing, WebGL counters,
# WebSocket send/receive log, synthetic keys and the interactivity probe.
INIT = r"""
(() => {
  if (window.__perf) return;
  const P = window.__perf = {frames: [], work: [], draws: [], binds: [], sends: [], recvs: [],
    created: 0, live: 0, uploads: 0, probe: null, walk: null, taps: []};
  try { performance.setResourceTimingBufferSize(100000); } catch (e) {}
  const raf = window.requestAnimationFrame.bind(window);
  let draws = 0, binds = 0;
  const cap = a => { if (a.length > 200000) a.splice(0, 100000); };
  raf(function tick(t) {
    P.frames.push(t); P.draws.push(draws); P.binds.push(binds); draws = 0; binds = 0;
    cap(P.frames); cap(P.draws); cap(P.binds);
    if (P.onFrame) P.onFrame(t);
    raf(tick);
  });
  window.requestAnimationFrame = cb => raf(t => {
    const s = performance.now();
    try { cb(t); } finally { P.work.push([s, performance.now() - s]); cap(P.work); }
  });
  const GL = window.WebGL2RenderingContext && WebGL2RenderingContext.prototype;
  if (GL) {
    for (const name of ["drawElements", "drawArrays", "drawElementsInstanced", "drawArraysInstanced"]) {
      const f = GL[name];
      GL[name] = function () { draws++; return f.apply(this, arguments); };
    }
    const bind = GL.bindTexture;
    GL.bindTexture = function () { binds++; return bind.apply(this, arguments); };
    const create = GL.createTexture;
    GL.createTexture = function () { P.created++; P.live++; return create.call(this); };
    const del = GL.deleteTexture;
    GL.deleteTexture = function (t) { if (t) P.live--; return del.call(this, t); };
    for (const name of ["texImage2D", "texSubImage2D"]) {
      const f = GL[name];
      GL[name] = function () { P.uploads++; return f.apply(this, arguments); };
    }
  }
  const instantiate = WebAssembly.instantiateStreaming;
  if (instantiate) WebAssembly.instantiateStreaming = async function () {
    P.wasmStart = performance.now();
    const r = await instantiate.apply(this, arguments);
    P.instance = r.instance; P.wasmReady = performance.now();
    return r;
  };
  P.memory = () => {
    const mem = P.instance && P.instance.exports.mem;
    return {wasm: mem ? mem.buffer.byteLength : 0,
      js: performance.memory ? performance.memory.usedJSHeapSize : 0,
      textures: P.live, created: P.created, uploads: P.uploads};
  };
  const Native = window.WebSocket;
  window.WebSocket = class extends Native {
    constructor(...args) {
      super(...args);
      this.binaryType = "arraybuffer";
      P.ws = this; P.wsCreated = performance.now();
      this.addEventListener("open", () => { P.wsOpen = performance.now(); });
      // CDP throttling does not touch WebSocket frames, so throttled profiles delay each
      // direction by half the profile latency here, preserving message order.
      let due = 0;
      this.addEventListener("message", e => {
        const delay = window.__wsDelay || 0;
        if (delay && !this.forwarding) {
          e.stopImmediatePropagation();
          due = Math.max(due + 0.01, performance.now() + delay);
          setTimeout(() => {
            if (this.readyState !== Native.OPEN) return;
            this.forwarding = true;
            this.dispatchEvent(new MessageEvent("message", {data: e.data}));
            this.forwarding = false;
          }, due - performance.now());
          return;
        }
        const now = performance.now();
        P.recvTotal = (P.recvTotal || 0) + 1;
        P.recvs.push([now, e.data.byteLength || e.data.size || e.data.length || 0]); cap(P.recvs);
        if (P.onRecv) P.onRecv(now);
      });
    }
    send(data) {
      const delay = window.__wsDelay || 0;
      if (delay) {
        this.sendDue = Math.max((this.sendDue || 0) + 0.01, performance.now() + delay);
        const now = performance.now();
        setTimeout(() => { if (this.readyState === Native.OPEN) this.sendNow(data, now); }, this.sendDue - now);
        return;
      }
      return this.sendNow(data, performance.now());
    }
    sendNow(data, now) {
      const b = data instanceof ArrayBuffer ? new Uint8Array(data) :
        ArrayBuffer.isView(data) ? new Uint8Array(data.buffer, data.byteOffset, data.byteLength) : new Uint8Array(0);
      const op = b.length > 1 ? b[1] : -1, arg = b.length > 2 && b[2] < 0x80 ? b[2] : -1;
      P.sends.push([now, op, arg]); cap(P.sends);
      const r = super.send(data);
      if (P.onSend) P.onSend(now, op, arg);
      return r;
    }
  };
  const CODES = ["ArrowDown", "ArrowLeft", "ArrowRight", "ArrowUp", "Enter"];
  P.key = (type, k) => {
    const c = document.querySelector("canvas");
    if (c) c.dispatchEvent(new KeyboardEvent(type, {key: CODES[k], code: CODES[k], bubbles: true, cancelable: true}));
  };
  // raw sends hand-encoded msgpack intents straight to the server, as a tap would.
  P.raw = bytes => { const t = performance.now(); P.ws.send(new Uint8Array(bytes)); return t; };
  // The probe presses dir most frames, releasing it every fifth frame so a key held across
  // a map change is not ignored. With skip it also taps Enter to page through dialogue.
  // The first move (or talk) the client sends marks the frame it became interactive.
  P.startProbe = (dir, skip) => {
    P.probe = {dir, skip, frame: 0, started: performance.now(), done: 0};
  };
  const probeFrame = () => {
    const p = P.probe;
    if (!p || p.done) return;
    const f = p.frame++ % 6;
    if (f === 0) P.key("keydown", p.dir);
    if (f === 4) { P.key("keyup", p.dir); if (p.skip) P.key("keydown", 4); }
    if (f === 5 && p.skip) P.key("keyup", 4);
  };
  // walk holds each [dir, n] run until the client has sent n moves that way.
  P.startWalk = runs => {
    P.walk = {runs, i: 0, n: 0, started: performance.now(), done: 0, last: 0};
    if (runs.length) P.key("keydown", runs[0][0]); else P.walk.done = performance.now();
  };
  P.stopWalk = () => {
    const w = P.walk;
    if (w && !w.done) { P.key("keyup", w.runs[w.i][0]); w.done = performance.now(); }
  };
  P.tap = dir => {
    const t = {dir, key: 0, sent: 0};
    P.taps.push(t);
    setTimeout(() => { t.key = performance.now(); P.key("keydown", dir); }, Math.random() * 17);
  };
  P.onFrame = probeFrame;
  P.onSend = (now, op, arg) => {
    const p = P.probe;
    if (p && !p.done && (op === 1 || (p.skip && op === 3))) {
      p.done = now; p.op = op;
      queueMicrotask(() => { P.key("keyup", p.dir); if (p.skip) P.key("keyup", 4); });
    }
    const w = P.walk;
    if (w && !w.done && op === 1 && arg === w.runs[w.i][0]) {
      w.last = now;
      if (++w.n === w.runs[w.i][1]) {
        const prev = w.runs[w.i][0];
        w.i++; w.n = 0;
        queueMicrotask(() => {
          P.key("keyup", prev);
          if (w.i < w.runs.length) P.key("keydown", w.runs[w.i][0]);
        });
        if (w.i === w.runs.length) w.done = now;
      }
    }
    const t = P.taps.length && P.taps[P.taps.length - 1];
    if (t && t.key && !t.sent && op === 1) {
      t.sent = now;
      queueMicrotask(() => P.key("keyup", t.dir));
    }
  };
  P.take = since => ({frames: P.frames.filter(t => t >= since), work: P.work.filter(w => w[0] >= since),
    draws: P.draws.slice(P.frames.findIndex(t => t >= since)), binds: P.binds.slice(P.frames.findIndex(t => t >= since)),
    sends: P.sends.filter(s => s[0] >= since), recvs: P.recvs.filter(r => r[0] >= since)});
  P.resources = since => performance.getEntriesByType("resource").filter(e => e.startTime >= since).map(e => ({
    name: e.name.replace(location.origin, ""), start: e.startTime, end: e.responseEnd,
    transfer: e.transferSize, body: e.encodedBodySize, decoded: e.decodedBodySize}));
})();
"""


def pct(values, q):
    if not values:
        return None
    v = sorted(values)
    k = (len(v) - 1) * q
    lo, hi = int(k), min(int(k) + 1, len(v) - 1)
    return v[lo] + (v[hi] - v[lo]) * (k - lo)


def summary(values):
    values = [v for v in values if v is not None]
    if not values:
        return {"n": 0}
    return {"n": len(values), "median": pct(values, .5), "p95": pct(values, .95), "max": max(values),
            "mean": statistics.fmean(values)}


def frame_stats(frames, work=(), draws=(), binds=()):
    gaps = [b - a for a, b in zip(frames, frames[1:])]
    if not gaps:
        return {}
    span = frames[-1] - frames[0]
    return {
        "frames": len(gaps), "fps": len(gaps) * 1000 / span if span else 0,
        "median": pct(gaps, .5), "p95": pct(gaps, .95), "p99": pct(gaps, .99), "max": max(gaps),
        "stdev": statistics.pstdev(gaps),
        "over16": sum(g > 16.7 * 1.25 for g in gaps), "over33": sum(g > 33.4 for g in gaps),
        "over16_pct": 100 * sum(g > 16.7 * 1.25 for g in gaps) / len(gaps),
        "work_median": pct([w[1] for w in work], .5), "work_p95": pct([w[1] for w in work], .95),
        "work_max": max((w[1] for w in work), default=None),
        "draws": pct([d for d in draws if d], .5), "binds": pct([b for b in binds if b], .5),
    }


class Version:
    """One build's server on a scratch database."""

    def __init__(self, root, scratch, port):
        self.root, self.scratch = Path(root).resolve(), Path(scratch).resolve()
        self.addr = f"127.0.0.1:{port}"
        self.url = f"http://{self.addr}"
        self.db = scratch / "bench.db"
        for f in scratch.glob("bench.db*"):
            f.unlink()
        self.child = None
        self.riders = 0
        self.dpr = 3

    def start(self):
        env = dict(os.environ, PUBLIC_URL=self.url, DISCORD_CLIENT_ID=smoke.CLIENT_ID,
                   DISCORD_CLIENT_SECRET=smoke.CLIENT_SECRET, DISCORD_URL=smoke.DISCORD.url)
        self.child = subprocess.Popen(
            [str(self.root / "build/lowtide"), "-addr", self.addr, "-db", str(self.db),
             "-env", str(self.scratch / "absent.env")],
            cwd=self.root, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, text=True, env=env)
        line = self.child.stderr.readline()
        if "Lowtide is listening" not in line:
            self.child.terminate()
            raise RuntimeError(line or "Lowtide did not start")

    def stop(self):
        if self.child:
            self.child.terminate()
            self.child.wait(timeout=10)
            self.child.stderr.close()
            self.child = None

    def rider(self, browser, save):
        """A fresh browser context signed in as a new rider with save imported."""
        self.riders += 1
        ctx = browser.new_context(viewport={"width": 390, "height": 844}, is_mobile=True, has_touch=True,
                                  device_scale_factor=self.dpr)
        ctx.add_init_script(INIT)
        smoke.DISCORD.user = smoke.discord_user(1000 + self.riders)
        assert ctx.request.get(self.url + "/auth/discord/login").ok
        token = next(c["value"] for c in ctx.cookies() if c["name"] == "lowtide_session")
        digest = hashlib.sha256(bytes.fromhex(token)).digest()
        with sqlite3.connect(self.db) as conn:
            player = conn.execute("SELECT player_id FROM sessions WHERE token_hash=?", (digest,)).fetchone()[0]
        subprocess.run([str(self.root / "build/lowtide"), "import", "-player", str(player), "-db", str(self.db)],
                       cwd=self.root, input=json.dumps(save).encode(), check=True)
        return ctx


def rider_save(pos=START, facing=DOWN, name="Bench"):
    starter = {"ID": 1, "Species": 0, "Level": 30, "XP": 27000, "HP": 90, "PP": [25, 16, 0, 0]}
    flyer = {"ID": 2, "Species": 51, "Level": 3, "HP": 0, "XP": 4, "PP": [0, 0, 0, 0]}
    return {"Party": [starter, flyer], "NextID": 3, "Bag": [5, 0, 3], "Money": 500, "Pos": dict(pos), "Dir": facing}


class Rider:
    """A playing page with its WebSocket messages decoded on the Python side."""

    def __init__(self, ctx, profile="local"):
        self.ctx, self.page = ctx, ctx.new_page()
        self.cdp = ctx.new_cdp_session(self.page)
        self.cdp.send("Network.enable")
        self.cdp.send("Performance.enable")
        self.incoming, self.errors, self.requests = [], [], []
        self.page.on("pageerror", lambda e: self.errors.append(str(e)))
        self.page.on("websocket", self.watch)
        self.cdp.on("Network.requestWillBeSent", lambda e: self.requests.append(
            {"id": e["requestId"], "url": e["request"]["url"], "bytes": 0, "cached": False}))
        self.cdp.on("Network.requestServedFromCache", lambda e: self.mark(e["requestId"], cached=True))
        self.cdp.on("Network.loadingFinished", lambda e: self.mark(e["requestId"], bytes=e["encodedDataLength"]))
        self.throttle(profile)
        if PROFILES[profile]:
            self.page.add_init_script(f"window.__wsDelay = {PROFILES[profile]['latency'] / 2}")
        self.maps = {}
        self.pos, self.facing = None, DOWN

    def mark(self, rid, **kw):
        for r in reversed(self.requests):
            if r["id"] == rid:
                r.update(kw)
                return

    def throttle(self, profile):
        cond = PROFILES[profile]
        self.cdp.send("Network.emulateNetworkConditions", {"offline": False, "latency": 0, "downloadThroughput": -1,
                                                           "uploadThroughput": -1, **(cond or {})})

    def watch(self, ws):
        if not ws.url.endswith("/play"):
            return
        ws.on("framereceived", lambda raw: self.receive(raw))

    def receive(self, raw):
        m = msgpack.unpackb(raw, raw=False, strict_map_key=False)
        self.incoming.append(m)
        if m.get("Player") and m["Player"].get("Pos"):
            self.pos, self.facing = m["Player"]["Pos"], m["Player"].get("Dir", self.facing)
        elif m.get("Pos") and m.get("Reset"):
            self.pos, self.facing = m["Pos"], m.get("Dir", self.facing)

    def js(self, expr, arg=None):
        return self.page.evaluate(expr, arg)

    def now(self):
        return self.js("performance.now()")

    def wait(self, pred, what, timeout=30):
        end = time.monotonic() + timeout
        while time.monotonic() < end:
            if v := pred():
                return v
            self.page.wait_for_timeout(25)
        raise TimeoutError(what)

    def message(self, pred, what, since=0, timeout=30):
        """The first decoded message after since matching pred, once the page has also received it.

        Python sees frames as they arrive; under a throttled profile the page sees them later.
        """
        found = self.wait(lambda: next(((i,) for i in range(since, len(self.incoming)) if pred(self.incoming[i])),
                                       None), what, timeout)[0]
        self.wait(lambda: self.js("__perf.recvTotal || 0") > found, what + " in page", timeout)
        return self.incoming[found]

    def map(self, url, map_id):
        if map_id not in self.maps:
            r = self.ctx.request.get(f"{url}/maps/{map_id}")
            self.maps[map_id] = r.json() if r.ok else None
        return self.maps[map_id]

    def metrics(self):
        return {m["name"]: m["value"] for m in self.cdp.send("Performance.getMetrics")["metrics"]}

    def probe(self, url, skip=False, timeout=40):
        """Press a direction until the client sends a move; returns when it did (page ms)."""
        d = probe_dir(self.map(url, self.pos["Map"]), self.pos, self.facing)
        self.js("([d, s]) => __perf.startProbe(d, s)", [d, skip])
        done = self.wait(lambda: self.js("__perf.probe.done && [__perf.probe.done, __perf.probe.op]"), "interactive", timeout)
        if done[1] == MOVE:
            m = self.map(url, self.pos["Map"])
            to = step(m, self.pos, d)
            if to and not exit_at(m, to):
                self.pos = {"Map": self.pos["Map"], "X": to[0], "Y": to[1]}
            self.facing = d
        self.page.wait_for_timeout(250)
        return done[0]


def tile(m, x, y):
    if 0 <= x < m["W"] and 0 <= y < m["H"]:
        return m["Tiles"][y * m["W"] + x]
    return -1


def exit_at(m, xy):
    return next((e for e in m.get("Exits") or [] if (e["X"], e["Y"]) == tuple(xy)), None)


def passable(m, x, y):
    if tile(m, x, y) not in WALKABLE:
        return False
    mask = m.get("Footprint") or m.get("Covered")
    if mask and len(mask) == len(m["Tiles"]) and mask[y * m["W"] + x]:
        return False
    return not any(n["X"] == x and n["Y"] == y for n in m.get("NPCs") or [])


def step(m, pos, d):
    x, y = pos["X"] + DX[d], pos["Y"] + DY[d]
    return (x, y) if passable(m, x, y) else None


def probe_dir(m, pos, facing):
    """A direction that only turns the rider, or failing that one that steps onto plain ground."""
    dirs = [d for d in (LEFT, RIGHT, UP, DOWN) if d != facing]
    for d in dirs:
        if not step(m, pos, d):
            return d
    for d in dirs:
        to = step(m, pos, d)
        if not exit_at(m, to) and tile(m, *to) != BRUSH:
            return d
    return dirs[0]


def bfs(m, start, goal=None, brush=False):
    """Shortest walking path avoiding tall grass and exits (except goal); returns tiles."""
    start = (start["X"], start["Y"])
    prev, queue = {start: None}, deque([start])
    while queue:
        cur = queue.popleft()
        if cur == goal:
            break
        for d in range(4):
            nxt = (cur[0] + DX[d], cur[1] + DY[d])
            if nxt in prev or not passable(m, *nxt) or tile(m, *nxt) == BRUSH and not brush:
                continue
            if exit_at(m, nxt) and nxt != goal:
                continue
            prev[nxt] = cur
            queue.append(nxt)
    if goal is not None and goal not in prev:
        return None
    end = goal if goal is not None else cur
    path = []
    while end is not None:
        path.append(end)
        end = prev[end]
    return path[::-1], prev


def runs(path):
    out = []
    for a, b in zip(path, path[1:]):
        d = next(d for d in range(4) if (a[0] + DX[d], a[1] + DY[d]) == b)
        if out and out[-1][0] == d:
            out[-1][1] += 1
        else:
            out.append([d, 1])
    return out


def farthest_route(m, pos):
    _, prev = bfs(m, pos)
    dist = {}
    for t in prev:
        n, cur = 0, t
        while prev[cur] is not None:
            n, cur = n + 1, prev[cur]
        dist[t] = n
    far = max(dist, key=lambda t: (dist[t], t))
    return bfs(m, pos, far)[0]


def resources_between(r, t0, t1):
    rows = r.js("t => __perf.resources(t)", t0)
    rows = [x for x in rows if x["start"] <= t1]
    return {
        "requests": len(rows), "transfer": sum(x["transfer"] for x in rows),
        "map_json": max((x["end"] - t0 for x in rows if x["name"].startswith("/maps/")), default=None),
        "assets": max((x["end"] - t0 for x in rows if "/assets/" in x["name"]), default=None),
        "asset_requests": sum("/assets/" in x["name"] for x in rows),
        "names": sorted({x["name"] for x in rows}),
    }


def transition(r, url, t0, kind, label, skip=False):
    """Measure from t0 (the intent leaving the page) until the client is interactive."""
    done = r.probe(url, skip=skip)
    data = r.js("t => __perf.take(t)", t0)
    reply = next((x[0] - t0 for x in data["recvs"]), None)
    frames = [f for f in data["frames"] if f <= done + 1]
    res = resources_between(r, t0, done)
    gaps = [b - a for a, b in zip(frames, frames[1:])]
    out = {"kind": kind, "label": label, "interactive": done - t0, "reply": reply,
           "longest_frame": max(gaps, default=None), "frames_over_50": sum(g > 50 for g in gaps), **res}
    return out


def travel(r, url, map_id, label):
    since = len(r.incoming)
    t0 = r.js("m => __perf.raw([0x93, 29, m, 0])", map_id)
    msg = r.message(lambda m: (m.get("Result") or {}).get("Travel") or m.get("Error"), "travel reply", since)
    if msg.get("Error"):
        return None
    r.pos, r.facing = msg["Player"]["Pos"], DOWN
    return transition(r, url, t0, "travel", label)


def walk(r, url, path, record=True):
    """Walk along path tiles, holding each direction like a player would."""
    plan = runs(path)
    m = r.map(url, r.pos["Map"])
    since = len(r.incoming)
    t0 = r.now()
    m0 = r.metrics() if record else None
    r.js("p => __perf.startWalk(p)", plan)
    try:
        r.wait(lambda: r.js("__perf.walk.done"), "walk", timeout=10 + 0.5 * len(path))
    except TimeoutError:
        r.js("__perf.stopWalk()")
        state = r.js("({i: __perf.walk.i, n: __perf.walk.n})")
        raise TimeoutError(f"walk stuck at {state} of {plan} from {r.pos} on map {r.pos['Map']}; recent {r.incoming[-3:]}")
    end = r.js("__perf.walk.last")
    last = path[-1]
    if not exit_at(m, last):
        r.pos = {"Map": r.pos["Map"], "X": last[0], "Y": last[1]}
        r.facing = plan[-1][0] if plan else r.facing
    battle = any((x.get("Player") or {}).get("Battle") for x in r.incoming[since:])
    if not record:
        return end, battle
    m1 = r.metrics()
    data = r.js("t => __perf.take(t)", t0)
    sends = [s[0] for s in data["sends"] if s[1] == MOVE]
    cadence = [b - a for a, b in zip(sends, sends[1:])]
    stats = frame_stats([f for f in data["frames"] if f <= end], data["work"], data["draws"], data["binds"])
    wall = (m1["Timestamp"] - m0["Timestamp"]) or 1
    stats.update({
        "steps": len(sends), "battle": battle,
        "cadence_median": pct(cadence, .5), "cadence_stdev": statistics.pstdev(cadence) if len(cadence) > 1 else None,
        "cpu_task": (m1["TaskDuration"] - m0["TaskDuration"]) / wall,
        "cpu_script": (m1["ScriptDuration"] - m0["ScriptDuration"]) / wall,
        "memory": r.js("__perf.memory()"),
    })
    return end, stats


def walk_to(r, url, goal, brush=False):
    m = r.map(url, r.pos["Map"])
    found = bfs(m, r.pos, tuple(goal), brush)
    if not found:
        return None
    return found[0]


def edge_exits(m):
    return [e for e in m.get("Exits") or [] if e["X"] in (0, m["W"] - 1) or e["Y"] in (0, m["H"] - 1)]


def cross(r, url, exit_, label, kind):
    """Walk onto an exit and measure the map change."""
    path = walk_to(r, url, (exit_["X"], exit_["Y"]))
    if not path or len(path) < 2:
        return None
    if len(path) > 2:
        walk(r, url, path[:-1], record=False)
        r.page.wait_for_timeout(300)
    since = len(r.incoming)
    d = runs(path[-2:])[0][0]
    r.js("p => __perf.startWalk(p)", [[d, 1]])
    r.wait(lambda: r.js("__perf.walk.done"), "exit step")
    t0 = r.js("__perf.walk.last")
    dest = exit_["To"]
    r.message(lambda m: (m.get("Player") or {}).get("Pos", {}).get("Map") == dest["Map"] or
              (m.get("Pos") or {}).get("Map") == dest["Map"], "arrival", since)
    r.pos, r.facing = dict(dest), d
    out = transition(r, url, t0, kind, label)
    out["to"] = dest["Map"]
    return out


def load(browser, v, profile, warm, label):
    """Open the game and measure until the rider can move."""
    ctx = v.rider(browser, rider_save())
    r = Rider(ctx, profile)
    out = []
    try:
        for attempt in range(2 if warm else 1):
            r.incoming.clear()
            r.requests.clear()
            r.page.goto(v.url + "/") if attempt == 0 else r.page.reload()
            r.message(lambda m: m.get("Player"), "first state", timeout=180)
            r.pos, r.facing = START, DOWN
            done = r.probe(v.url, timeout=180)
            nav = r.js("""() => { const n = performance.getEntriesByType('navigation')[0];
              return {ttfb: n.responseStart, dcl: n.domContentLoadedEventEnd,
                wasm: (performance.getEntriesByType('resource').find(e => e.name.includes('.wasm')) || {}).responseEnd,
                instantiated: __perf.wasmReady, socket: __perf.wsOpen,
                first_state: (__perf.recvs[0] || [])[0]}; }""")
            res = r.js("() => __perf.resources(0)")
            reqs = [q for q in r.requests if not q["url"].startswith("ws")]
            out.append({"label": label, "profile": profile, "warm": attempt == 1, "interactive": done, **nav,
                        "requests": len(reqs), "transfer": sum(q["bytes"] for q in reqs),
                        "cached": sum(q["cached"] for q in reqs),
                        "asset_names": sorted(x["name"] for x in res if "/assets/" in x["name"]),
                        "memory": r.js("__perf.memory()")})
            r.page.wait_for_timeout(500)
        return out[-1], r.errors
    finally:
        ctx.close()


def landing_maps(r, url):
    maps = []
    for map_id in range(64):
        m = r.map(url, map_id)
        if m is None:
            break
        if m.get("Region") is not None:
            maps.append(map_id)
    return maps


def tour(browser, v, profile, args):
    """Fast travel to every outdoor map twice, walking each one the first time."""
    ctx = v.rider(browser, rider_save())
    r = Rider(ctx, profile)
    result = {"travel": [], "walks": {}, "exits": [], "doors": [], "battles": [], "memory": [], "bytes": []}
    try:
        r.page.goto(v.url + "/")
        r.message(lambda m: m.get("Player"), "first state", timeout=180)
        r.pos = START
        r.probe(v.url, timeout=180)
        targets = landing_maps(r, v.url)
        if args.maps:
            targets = [m for m in targets if m in args.maps]
        names = {i: r.map(v.url, i)["Name"] for i in targets}
        result["names"] = names
        for rnd in range(args.rounds):
            for map_id in targets:
                if r.pos["Map"] == map_id:
                    if rnd > 0:
                        continue
                else:
                    t = travel(r, v.url, map_id, names[map_id])
                    if not t:
                        continue
                    t["warm"] = rnd > 0
                    result["travel"].append(t)
                if rnd == 0 and profile == "local" and "walk" in args.suites:
                    m = r.map(v.url, map_id)
                    path = farthest_route(m, r.pos)
                    path = path + path[-2::-1]
                    r.page.wait_for_timeout(400)
                    _, stats = walk(r, v.url, path)
                    stats["npcs"] = len(m.get("NPCs") or [])
                    result["walks"][str(map_id)] = stats
                    bytes_now = sum(q["bytes"] for q in r.requests)
                    result["bytes"].append({"map": map_id, "cumulative": bytes_now, "memory": r.js("__perf.memory()")})
                    if stats["battle"]:
                        flee(r)
                if rnd == 0:
                    result["memory"].append({"map": map_id, **r.js("__perf.memory()")})
            if profile == "local" and rnd == 0 and "walk" in args.suites:
                result["after_tour_bytes"] = sum(q["bytes"] for q in r.requests)
        # A suite that gets stuck records its error rather than discarding the whole run.
        for suite, key, fn in (("exits", "exits", lambda: exits(r, v.url, targets, names, args)),
                               ("doors", "doors", lambda: doors(r, v.url, args)),
                               ("battle", "battles", lambda: battles(r, v.url, args))):
            if suite in args.suites:
                try:
                    result[key] = fn()
                except (TimeoutError, StopIteration) as e:
                    result.setdefault("suite_errors", []).append(f"{suite}: {e}"[:400])
                    print(f"{suite} failed: {e}"[:400], flush=True)
        result["final_memory"] = r.js("__perf.memory()")
        result["total_bytes"] = sum(q["bytes"] for q in r.requests)
        result["asset_names"] = sorted({q["url"].split("/assets/", 1)[1].split("/", 1)[-1]
                                        for q in r.requests if "/assets/" in q["url"]})
        result["errors"] = r.errors
        return result
    finally:
        ctx.close()


def flee(r):
    msg = next(m for m in reversed(r.incoming) if (m.get("Player") or {}).get("Battle"))
    since = len(r.incoming)
    turn = msg["Player"].get("Turn", 0)
    t0 = r.js("t => __perf.raw([0x93, 7, 0, t])", turn)
    r.message(lambda m: m.get("Player") and not m["Player"].get("Battle"), "fled", since)
    return t0


def exits(r, url, targets, names, args):
    """Walk out of each town over its nearest edge and back in."""
    out = []
    for map_id in targets:
        m = r.map(url, map_id)
        if not names[map_id] or m.get("Region") is None:
            continue
        for rnd in range(args.exit_rounds):
            if r.pos["Map"] != map_id:
                if not travel(r, url, map_id, names[map_id]):
                    break
            best = None
            for e in edge_exits(m):
                p = walk_to(r, url, (e["X"], e["Y"]))
                if p and (best is None or len(p) < len(best[1])):
                    best = (e, p)
            if not best:
                break
            e = best[0]
            there = cross(r, url, e, f"{names[map_id]} -> {e['To']['Map']}", "exit")
            if not there:
                break
            there["warm"] = rnd > 0
            out.append(there)
            back_map = r.map(url, r.pos["Map"])
            back = [x for x in edge_exits(back_map) if x["To"]["Map"] == map_id]
            back.sort(key=lambda x: abs(x["X"] - r.pos["X"]) + abs(x["Y"] - r.pos["Y"]))
            if back:
                b = cross(r, url, back[0], f"{e['To']['Map']} -> {names[map_id]}", "exit")
                if b:
                    b["warm"] = True
                    out.append(b)
    return out


def doors(r, url, args):
    """Enter and leave each building reachable from a fast travel landing."""
    out = []
    for map_id in args.door_maps:
        for rnd in range(args.exit_rounds):
            if not travel(r, url, map_id, ""):
                break
            m = r.map(url, map_id)
            for e in sorted(m.get("Exits") or [], key=lambda e: (e["To"]["Map"], e["X"])):
                inside = r.map(url, e["To"]["Map"])
                if e in edge_exits(m) or not inside:
                    continue
                if r.pos["Map"] != map_id and not travel(r, url, map_id, ""):
                    break
                into = cross(r, url, e, f"{m['Name']} -> {inside['Name']}", "door")
                if not into:
                    continue
                into["warm"], into["room"] = rnd > 0, inside.get("Room", 0)
                out.append(into)
                leave = [x for x in inside.get("Exits") or [] if x["To"]["Map"] == map_id]
                if leave:
                    b = cross(r, url, leave[0], f"{inside['Name']} -> {m['Name']}", "door-exit")
                    if b:
                        b["warm"], b["room"] = True, inside.get("Room", 0)
                        out.append(b)
    return out


def battles(r, url, args):
    """Step through tall grass until a wild battle starts, then run away."""
    out = []
    for _ in range(args.battles):
        if not travel(r, url, args.battle_map, ""):
            return out
        m = r.map(url, args.battle_map)
        found = None
        _, prev = bfs(m, r.pos, brush=True)
        for t in sorted(prev, key=lambda t: len(bfs(m, r.pos, t, True)[0])):
            if tile(m, *t) == BRUSH:
                for d in range(4):
                    n = (t[0] + DX[d], t[1] + DY[d])
                    if passable(m, *n) and tile(m, *n) == BRUSH and not exit_at(m, n):
                        found = (t, d)
                        break
            if found:
                break
        if not found:
            return out
        path = bfs(m, r.pos, found[0], True)[0]
        walk(r, url, path, record=False)
        since = len(r.incoming)
        d, back = found[1], 3 - found[1]
        r.js("p => __perf.startWalk(p)", [[d, 1], [back, 1]] * 60)
        try:
            msg = r.message(lambda m: (m.get("Player") or {}).get("Battle"), "wild battle", since, timeout=60)
        except TimeoutError:
            r.js("__perf.stopWalk()")
            print("no wild battle; travelling back to retry", flush=True)
            continue
        r.js("__perf.stopWalk()")
        sends = r.js("__perf.sends.filter(s => s[1] === 1).map(s => s[0])")
        recv = r.js("__perf.recvs.map(x => x[0])")
        # The battle began with the last step the server accepted before its reply.
        t0 = max(s for s in sends if s < max(recv))
        r.page.wait_for_timeout(4000)
        data = r.js("t => __perf.take(t)", t0)
        frames = data["frames"]
        gaps = [b - a for a, b in zip(frames, frames[1:])]
        res = resources_between(r, t0, t0 + 4000)
        out.append({"kind": "battle-entry", "reply": next((x[0] - t0 for x in data["recvs"]), None),
                    "longest_frame": max(gaps, default=None), "frames_over_50": sum(g > 50 for g in gaps), **res})
        r.pos = msg["Player"]["Pos"]
        r.facing = msg["Player"].get("Dir", d)
        t1 = flee(r)
        done = r.probe(url, skip=True)
        data = r.js("t => __perf.take(t)", t1)
        out.append({"kind": "battle-exit", "interactive": done - t1,
                    "reply": next((x[0] - t1 for x in data["recvs"]), None)})
    return out


def input_latency(browser, v, args):
    """Tap left and right on open ground and time each key until the move is sent and drawn."""
    ctx = v.rider(browser, rider_save())
    r = Rider(ctx)
    try:
        r.page.goto(v.url + "/")
        r.message(lambda m: m.get("Player"), "first state", timeout=180)
        r.pos = START
        r.probe(v.url, timeout=180)
        m = r.map(v.url, r.pos["Map"])
        _, prev = bfs(m, r.pos)
        spot = next(t for t in sorted(prev, key=lambda t: abs(t[0] - START["X"]) + abs(t[1] - START["Y"]))
                    if all(passable(m, t[0] + k, t[1]) and tile(m, t[0] + k, t[1]) != BRUSH and
                           not exit_at(m, (t[0] + k, t[1])) for k in (-1, 0, 1)))
        walk(r, v.url, bfs(m, r.pos, spot)[0], record=False)
        r.page.wait_for_timeout(500)
        samples = []
        for i in range(args.taps):
            d = LEFT if i % 2 == 0 else RIGHT
            r.js("d => __perf.tap(d)", d)
            r.wait(lambda: r.js("(t => t.sent)(__perf.taps[__perf.taps.length - 1])"), "tap sent")
            r.page.wait_for_timeout(380)
            tap = r.js("__perf.taps[__perf.taps.length - 1]")
            drawn = r.js("t => (__perf.work.find(w => w[0] > t) || [0, 0])", tap["sent"])
            ack = r.js("t => (__perf.recvs.find(x => x[0] > t) || [0])[0]", tap["sent"])
            samples.append({"sent": tap["sent"] - tap["key"], "drawn": drawn[0] + drawn[1] - tap["key"],
                            "ack": ack - tap["sent"] if ack else None})
        return samples
    finally:
        ctx.close()


def crowd(browser, v, args):
    """Walk the same Del Mar route alone and among riders pacing beside it."""
    ctx = v.rider(browser, rider_save())
    r = Rider(ctx)
    bots = []
    try:
        r.page.goto(v.url + "/")
        r.message(lambda m: m.get("Player"), "first state", timeout=180)
        r.pos = START
        r.probe(v.url, timeout=180)
        m = r.map(v.url, 0)
        route = farthest_route(m, START)
        route = route[:16]
        out = {}
        spots = []
        _, prev = bfs(m, START)
        on_route = set(route)
        for t in sorted(prev, key=lambda t: abs(t[0] - START["X"]) + abs(t[1] - START["Y"])):
            if t in on_route or any(abs(t[0] - s[0]) < 2 and t[1] == s[1] for s in spots):
                continue
            if all(passable(m, t[0] + k, t[1]) and not exit_at(m, (t[0] + k, t[1])) and tile(m, t[0] + k, t[1]) != BRUSH
                   for k in (-1, 0, 1)):
                spots.append(t)
            if len(spots) == args.bots:
                break
        for label in ("alone", "crowd"):
            if label == "crowd":
                for i, s in enumerate(spots):
                    bctx = v.rider(browser, rider_save({"Map": 0, "X": s[0], "Y": s[1]}))
                    page = bctx.new_page()
                    page.goto(v.url + "/auth/session")
                    page.evaluate("""() => {
                      const ws = new WebSocket(location.origin.replace('http', 'ws') + '/play');
                      ws.binaryType = 'arraybuffer';
                      let seq = 0, d = 1;
                      ws.onopen = () => setInterval(() => {
                        seq++; d = 3 - d; ws.send(new Uint8Array([0x94, 1, d, 0, seq % 120 + 1]));
                      }, 420 + Math.random() * 60);
                    }""")
                    bots.append(bctx)
                r.page.wait_for_timeout(1500)
            samples = []
            for _ in range(args.crowd_rounds):
                if r.pos["Map"] != 0 or (r.pos["X"], r.pos["Y"]) != route[0]:
                    travel(r, v.url, 0, "Del Mar")
                    walk(r, v.url, bfs(m, r.pos, route[0])[0], record=False)
                r.page.wait_for_timeout(300)
                _, stats = walk(r, v.url, route + route[-2::-1])
                samples.append(stats)
            visible = r.js("__perf.recvs.length")
            out[label] = merge_walks(samples)
            out[label]["messages"] = visible
        out["bots"] = len(spots)
        return out
    finally:
        for b in bots:
            b.close()
        ctx.close()


def merge_walks(samples):
    keys = [k for k in samples[0] if isinstance(samples[0][k], (int, float)) and not isinstance(samples[0][k], bool)]
    return {k: statistics.median(s[k] for s in samples if s.get(k) is not None) if any(s.get(k) is not None for s in samples) else None
            for k in keys}


def sizes(v, browser):
    dist = v.root / "internal/web/dist"
    files = [p for p in dist.rglob("*") if p.is_file()]
    wasm = dist / "game.wasm"
    out = {"wasm_raw": wasm.stat().st_size,
           "wasm_gz": (dist / "game.wasm.gz").stat().st_size if (dist / "game.wasm.gz").exists() else len(gzip.compress(wasm.read_bytes(), 9)),
           "wasm_br": (dist / "game.wasm.br").stat().st_size if (dist / "game.wasm.br").exists() else None,
           "dist_total": sum(p.stat().st_size for p in files if p.suffix not in (".gz", ".br")),
           "server_binary": (v.root / "build/lowtide").stat().st_size}
    assets = [p for p in files if "assets" in p.parts]
    out["assets_total"] = sum(p.stat().st_size for p in assets)
    out["assets_count"] = len(assets)
    by_kind = {}
    hashes = {}
    for p in assets:
        kind = p.name.split("-")[0].split(".")[0]
        by_kind.setdefault(kind, [0, 0])
        by_kind[kind][0] += 1
        by_kind[kind][1] += p.stat().st_size
        hashes.setdefault(hashlib.sha256(p.read_bytes()).hexdigest(), []).append(p.name)
    out["assets_by_kind"] = by_kind
    out["duplicates"] = [names for names in hashes.values() if len(names) > 1]
    out["largest"] = sorted(((p.stat().st_size, p.name) for p in assets), reverse=True)[:12]
    out["asset_files"] = sorted(p.name for p in assets)
    try:
        from PIL import Image
        decoded = 0
        for p in assets:
            if p.suffix == ".png":
                with Image.open(p) as im:
                    decoded += im.width * im.height * 4
        out["assets_decoded_rgba"] = decoded
    except Exception:  # noqa: BLE001
        pass
    ctx = v.rider(browser, rider_save())
    maps = {}
    for map_id in range(64):
        resp = ctx.request.get(f"{v.url}/maps/{map_id}")
        if not resp.ok:
            break
        body = resp.body()
        maps[map_id] = {"name": json.loads(body)["Name"], "raw": len(body), "gz": len(gzip.compress(body, 6)),
                        "encoding": resp.headers.get("content-encoding", "")}
    ctx.close()
    out["maps"] = maps
    return out


def run(args):
    scratch = REPO / "build/perf" / args.label
    scratch.mkdir(parents=True, exist_ok=True)
    smoke.DISCORD = smoke.FakeDiscord()
    v = Version(args.root, scratch, args.port)
    v.dpr = args.dpr
    commit = subprocess.run(["git", "-C", str(v.root), "rev-parse", "--short", "HEAD"], capture_output=True, text=True).stdout.strip()
    result = {"label": args.label, "commit": commit, "root": str(v.root), "started": time.strftime("%Y-%m-%d %H:%M:%S"),
              "host": {"platform": platform.platform(), "cpus": os.cpu_count(), "python": platform.python_version()},
              "args": {k: v_ for k, v_ in vars(args).items() if k not in ("compare",)}}
    v.start()
    try:
        with sync_playwright() as pw:
            browser = pw.chromium.launch(args=["--enable-precise-memory-info"])
            result["host"]["browser"] = browser.version
            if "sizes" in args.suites:
                result["sizes"] = sizes(v, browser)
                print("sizes done", flush=True)
            if "load" in args.suites:
                result["load"] = []
                for profile in args.profiles:
                    for i in range(args.loads[profile]):
                        for warm in (False, True):
                            sample, errors = load(browser, v, profile, warm, args.label)
                            result["load"].append(sample)
                            if errors:
                                result.setdefault("errors", []).extend(errors)
                    print(f"load {profile} done", flush=True)
            if "input" in args.suites:
                result["input"] = input_latency(browser, v, args)
                print("input done", flush=True)
            if "crowd" in args.suites:
                result["crowd"] = crowd(browser, v, args)
                print("crowd done", flush=True)
            if args.tour:
                result["tours"] = {}
                for profile in args.profiles:
                    result["tours"][profile] = []
                    for i in range(args.tours[profile]):
                        sub = argparse.Namespace(**vars(args))
                        if i > 0:
                            sub.suites = [s for s in args.suites if s not in ("walk", "exits", "doors", "battle")]
                        if profile != "local":
                            # Under 3g's 1.1 s round trip the exit walker stalls, so it only times travel.
                            keep = ("exits", "doors") if profile == "4g" else ()
                            sub.suites = [s for s in sub.suites if s in keep]
                        try:
                            result["tours"][profile].append(tour(browser, v, profile, sub))
                            print(f"tour {profile} {i} done", flush=True)
                        except (TimeoutError, StopIteration) as e:
                            result.setdefault("errors", []).append(f"tour {profile} {i}: {e}"[:400])
                            print(f"tour {profile} {i} failed: {e}"[:400], flush=True)
            browser.close()
    finally:
        v.stop()
    result["finished"] = time.strftime("%Y-%m-%d %H:%M:%S")
    return result


# ---------------------------------------------------------------- comparison report

def fmt(x, unit=""):
    if x is None:
        return "–"
    if unit == "B":
        return f"{x / 1e6:.2f} MB" if x >= 1e6 else f"{x / 1e3:.1f} kB"
    if isinstance(x, float):
        return f"{x:.1f}{unit}"
    return f"{x}{unit}"


def change(a, b, lower_better=True):
    if a in (None, 0) or b is None:
        return ""
    d = 100 * (b - a) / a
    return f" ({d:+.0f}%)"


def headline(r):
    """The section 7 metrics for one result file."""
    out = {}
    s = r.get("sizes", {})
    out["WASM transfer (gzip)"] = (s.get("wasm_gz"), "B")
    out["WASM transfer (Brotli)"] = (s.get("wasm_br"), "B")
    out["WASM raw"] = (s.get("wasm_raw"), "B")
    out["Client assets (deployed)"] = (s.get("assets_total"), "B")
    loads = r.get("load", [])
    for profile in ("local", "4g", "3g"):
        for warm in (False, True):
            xs = [x["interactive"] for x in loads if x["profile"] == profile and x["warm"] == warm]
            if xs:
                name = f"{'Warm' if warm else 'Cold'} load to interactive, {profile} (median)"
                out[name] = (pct(xs, .5), " ms")
                out[name.replace("median", "p95")] = (pct(xs, .95), " ms")
    for profile in ("local", "4g", "3g"):
        tours = (r.get("tours") or {}).get(profile) or []
        for warm in (False, True):
            xs = [t["interactive"] for tour in tours for t in tour["travel"] if t["warm"] == warm]
            if xs:
                name = f"{'Warm' if warm else 'Cold'} fast travel, {profile} (median)"
                out[name] = (pct(xs, .5), " ms")
                out[name.replace("median", "p95")] = (pct(xs, .95), " ms")
        exits = [t for tour in tours for t in tour.get("exits", [])]
        for warm in (False, True):
            xs = [t["interactive"] for t in exits if t["warm"] == warm]
            if xs:
                out[f"{'Warm' if warm else 'Cold'} walking map change, {profile} (median)"] = (pct(xs, .5), " ms")
    walks = [w for tour in (r.get("tours") or {}).get("local", []) for w in tour.get("walks", {}).values()]
    if walks:
        frames = sum(w["frames"] for w in walks)
        out["Average FPS while walking (all maps)"] = (sum(w["fps"] * w["frames"] for w in walks) / frames, "")
        out["Median frame time (median of maps)"] = (statistics.median(w["median"] for w in walks), " ms")
        out["p95 frame time (median of maps)"] = (statistics.median(w["p95"] for w in walks), " ms")
        out["p99 frame time (median of maps)"] = (statistics.median(w["p99"] for w in walks), " ms")
        out["Worst map p99 frame time"] = (max(w["p99"] for w in walks), " ms")
        out["Frames > 33 ms (all maps)"] = (sum(w["over33"] for w in walks), "")
        out["Game callback p95 (median of maps)"] = (statistics.median(w["work_p95"] for w in walks if w["work_p95"]), " ms")
        out["Main-thread CPU while walking"] = (100 * statistics.median(w["cpu_task"] for w in walks), " %")
    inp = r.get("input") or []
    if inp:
        out["Input latency: key to move sent (median)"] = (pct([x["sent"] for x in inp], .5), " ms")
        out["Input latency: key to moved frame drawn (median)"] = (pct([x["drawn"] for x in inp], .5), " ms")
        out["Input latency: key to moved frame drawn (p95)"] = (pct([x["drawn"] for x in inp], .95), " ms")
    tours = (r.get("tours") or {}).get("local") or []
    if tours and tours[0].get("final_memory"):
        out["WASM memory after touring all maps"] = (tours[0]["final_memory"]["wasm"], "B")
        out["WebGL textures alive after tour"] = (tours[0]["final_memory"]["textures"], "")
    cold = [x for x in loads if x["profile"] == "local" and not x["warm"]]
    if cold:
        out["Initial load transfer"] = (statistics.median(x["transfer"] for x in cold), "B")
        out["Initial load requests"] = (statistics.median(x["requests"] for x in cold), "")
        warm = [x for x in loads if x["profile"] == "local" and x["warm"]]
        if warm:
            out["Warm reload transfer"] = (statistics.median(x["transfer"] for x in warm), "B")
    if tours and tours[0].get("total_bytes"):
        out["Bytes after exploring every map"] = (tours[0]["total_bytes"], "B")
    return out


def compare(files):
    results = [json.loads(Path(f).read_text()) for f in files]
    heads = [headline(r) for r in results]
    keys = []
    for h in heads:
        keys += [k for k in h if k not in keys]
    lines = ["| Metric | " + " | ".join(f"{r['label']} ({r['commit']})" for r in results) + " |",
             "|---|" + "---|" * len(results)]
    for k in keys:
        base = heads[0].get(k, (None, ""))[0]
        cells = []
        for i, h in enumerate(heads):
            val, unit = h.get(k, (None, ""))
            cells.append(fmt(val, unit) + (change(base, val) if i else ""))
        lines.append(f"| {k} | " + " | ".join(cells) + " |")
    print("\n".join(lines))
    print()
    # Per-map walking and travel tables.
    maps = []
    for r in results:
        for tour in (r.get("tours") or {}).get("local", [])[:1]:
            maps += [int(k) for k in tour.get("walks", {}) if int(k) not in maps]
    print("| Map | " + " | ".join(f"{r['label']} median/p95/p99 ms, fps, draws" for r in results) + " |")
    print("|---|" + "---|" * len(results))
    for m in sorted(maps):
        cells, name = [], ""
        for r in results:
            tour = ((r.get("tours") or {}).get("local") or [{}])[0]
            w = tour.get("walks", {}).get(str(m))
            name = name or (tour.get("names") or {}).get(str(m), str(m))
            cells.append(f"{w['median']:.1f}/{w['p95']:.1f}/{w['p99']:.1f}, {w['fps']:.0f}, {w['draws'] or 0:.0f}" if w else "–")
        print(f"| {name} | " + " | ".join(cells) + " |")
    print()
    print("| Map | " + " | ".join(f"{r['label']} cold / warm travel ms" for r in results) + " |")
    print("|---|" + "---|" * len(results))
    for m in sorted(maps):
        cells, name = [], ""
        for r in results:
            tours = (r.get("tours") or {}).get("local") or []
            name = name or ((tours or [{}])[0].get("names") or {}).get(str(m), str(m))
            cold = [t["interactive"] for t in tours for t in t["travel"] if not t["warm"] and t["label"] == name]
            warm = [t["interactive"] for t in tours for t in t["travel"] if t["warm"] and t["label"] == name]
            cells.append(f"{fmt(pct(cold, .5))} / {fmt(pct(warm, .5))}")
        print(f"| {name} | " + " | ".join(cells) + " |")


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("--root", default=str(REPO), help="worktree with a `make` build")
    p.add_argument("--label", default="head")
    p.add_argument("--port", type=int, default=18400)
    p.add_argument("--out")
    p.add_argument("--suites", default="sizes,load,input,crowd,walk,exits,doors,battle")
    p.add_argument("--profiles", default="local,4g,3g")
    p.add_argument("--loads", default="local=7,4g=5,3g=3", help="cold/warm load pairs per profile")
    p.add_argument("--tours", default="local=3,4g=1,3g=1", help="fast travel tours per profile")
    p.add_argument("--rounds", type=int, default=2, help="visits per map in each tour")
    p.add_argument("--maps", default="", help="limit tours to these map ids")
    p.add_argument("--exit-rounds", type=int, default=2)
    p.add_argument("--door-maps", default="2")
    p.add_argument("--battle-map", type=int, default=1)
    p.add_argument("--battles", type=int, default=3)
    p.add_argument("--taps", type=int, default=40)
    p.add_argument("--bots", type=int, default=8)
    p.add_argument("--crowd-rounds", type=int, default=2)
    p.add_argument("--dpr", type=float, default=3, help="device pixel ratio of the 390x844 phone viewport")
    p.add_argument("--compare", nargs="+")
    args = p.parse_args()
    if args.compare:
        compare(args.compare)
        return
    args.suites = args.suites.split(",")
    args.profiles = args.profiles.split(",")
    args.loads = {k: int(v) for k, v in (x.split("=") for x in args.loads.split(","))}
    args.tours = {k: int(v) for k, v in (x.split("=") for x in args.tours.split(","))}
    args.maps = [int(x) for x in args.maps.split(",") if x]
    args.door_maps = [int(x) for x in args.door_maps.split(",") if x]
    args.tour = any(s in args.suites for s in ("walk", "exits", "doors", "battle", "travel"))
    random.seed(1)
    result = run(args)
    text = json.dumps(result, indent=1)
    if args.out:
        Path(args.out).parent.mkdir(parents=True, exist_ok=True)
        Path(args.out).write_text(text)
    else:
        print(text)


if __name__ == "__main__":
    main()
