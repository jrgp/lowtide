"""Record the sign-in page's gameplay trailer from the compiled game.

Runs the real server on a temporary database with the test-only fake Discord, seeds riders
with readme_screenshots' saves, and plays the real WASM client in Chromium at 1280x720 with
the desktop keyboard and mouse, as synthetic players: a walk through Key Largo's harbor, a
wild encounter in Sunline's beach grass, a battle that ends in a catch, a gym leader's
challenge and a duel between two riders on Del Mar's beach. Chromium's screencast streams
every painted frame of the recorded rider's page; FFmpeg cuts the scenes, joins them with
short crossfades and encodes a silent H.264 MP4. The poster is a lossless screenshot of the
opening scene.

The game rolls its encounters and catches at random, so a take whose catch fails is played
again with a fresh rider.

Usage: python3 tools/trailer.py [OUTPUT_DIR]
       (default docs/screenshots: landing-trailer.mp4 and landing-trailer.png; needs FFmpeg
       with libx264 or libopenh264, and oxipng)
"""
import base64
import io
import shutil
import subprocess
import sys
import time
from pathlib import Path
from tempfile import TemporaryDirectory

from PIL import Image
from playwright.sync_api import sync_playwright

import browser_smoke as smoke
from browser_smoke import GOLD, center
from readme_screenshots import ROSTER, monster, save, seed
from trade_smoke import answer

ROOT = Path(__file__).resolve().parent.parent
SIZE = {"width": 1280, "height": 720}  # The desktop layout fills 16:9 at exactly 3x.
EXTRA = {"width": 426, "height": 240}
FPS = 30
FADE = 0.5  # Seconds of crossfade between scenes.
TAKES = 30
# Sunline's monsters the trailer catches: Chips, Crimp, Foam, Taffy, Wisp and Drift.
FEATURED = {10, 12, 13, 14, 18, 20}


def lead(state, species, level):
    """Put a monster that knows its first four learnset moves at the head of a party."""
    state["Party"][0] = monster(1, species, level, ROSTER[species][5][1:5])
    return state


class Recorder:
    """Saves every frame Chromium paints for a page, with the time it was shown."""

    def __init__(self, g, folder):
        self.g, self.folder, self.frames = g, folder, []
        folder.mkdir(parents=True, exist_ok=True)
        g.cdp.on("Page.screencastFrame", self.frame)

    def frame(self, event):
        assert len(self.frames) < 4000, "a scene ran far too long"  # Each frame is a few hundred KB.
        path = self.folder / f"{len(self.frames):05d}.jpg"
        path.write_bytes(base64.b64decode(event["data"]))
        self.frames.append((event["metadata"]["timestamp"], path))
        if not self.g.page.is_closed():
            self.g.cdp.send("Page.screencastFrameAck", {"sessionId": event["sessionId"]})

    def start(self):
        self.g.page.bring_to_front()
        self.g.cdp.send("Page.startScreencast", {"format": "jpeg", "quality": 95, "everyNthFrame": 1})
        smoke.wait(self.g.page, lambda: self.frames, "first screencast frame")
        return self

    def stop(self):
        self.g.page.wait_for_timeout(200)
        self.g.cdp.send("Page.stopScreencast")
        self.end = time.time()

    def clip(self, start, end):
        """The frames shown from start to end, as an FFmpeg concat script."""
        assert self.frames[0][0] <= start < end <= self.end, (start, end, self.frames[0][0], self.end)
        times = [t for t, _ in self.frames] + [self.end]
        first = max(i for i, t in enumerate(times[:-1]) if t <= start)
        lines = ["ffconcat version 1.0"]
        for i in range(first, len(self.frames)):
            if times[i] >= end:
                break
            lines += [f"file '{self.frames[i][1]}'", f"duration {min(times[i + 1], end) - max(times[i], start):.6f}"]
        lines.append(lines[-2])  # The concat demuxer drops the last entry's duration without this.
        return "\n".join(lines) + "\n"


def rider(browser, url, db, state, size=SIZE):
    """A rider at the recorded size, or an unrecorded one drawn small to leave Chromium the
    time to paint the recorded rider's every frame."""
    g = smoke.Game(browser, mobile=False)
    g.page.set_viewport_size(size)
    seed(g, url, db, state)
    if size == SIZE:
        g.report()  # Lay out before recording; the report runs a Go program.
    return g


def ready(g):
    smoke.interact_ready(g, g.report()["compact"]["interact"], "overworld controls")


def walk(g, key, pred, name):
    """Hold an arrow key until the server moves the rider to where pred holds."""
    since = len(g.incoming)
    g.page.keyboard.down(key)
    try:
        return g.message(lambda m: m.get("Pos") and pred(m["Pos"]), name, since=since, timeout=15)["Pos"]
    finally:
        g.page.keyboard.up(key)


def click(g, rect):
    g.tap(*center(rect))


def can_move(g):
    g.read_until(lambda: g.pixel(g.report()["moves"][0]["Min"]["X"] + 3, g.report()["moves"][0]["Min"]["Y"] + 3) == GOLD,
                 "battle moves")


def town(browser, url, db, work):
    """Key Largo's harbor: a walk along the plaza to the Water Gym's boardwalk while two other
    riders go about their day."""
    others = [rider(browser, url, db, save("Nia", 17, (2, 20, 3, 0)), EXTRA),
              rider(browser, url, db, save("Theo", 27, (2, 19, 10, 1)), EXTRA)]
    for o in others:
        o.launch(url, signed_in=True)
    g = rider(browser, url, db, save("Marisol", 32, (2, 3, 9, 2)))
    rec = Recorder(g, work / "town")
    g.launch(url, signed_in=True)
    rec.start()
    start = time.time()
    g.message(lambda m: len(m.get("Nearby") or []) == 2, "both riders nearby")
    g.page.wait_for_timeout(900)
    others[0].page.keyboard.down("ArrowDown")
    walk(g, "ArrowRight", lambda p: p["X"] >= 17, "Marisol crosses the plaza")
    others[0].page.keyboard.up("ArrowDown")
    walk(g, "ArrowRight", lambda p: p["X"] >= 25, "Marisol reaches the boardwalk")
    g.page.wait_for_timeout(600)
    end = time.time()
    poster = g.page.screenshot()
    rec.stop()
    for o in (*others, g):
        o.page.context.close()
    return [(rec, start, end)], poster


def wild(browser, url, db, work, take):
    """Sunline's beach grass until a wild monster appears, then a strike and a Grip Snare
    that holds. Returns None when the wild monster isn't FEATURED or the catch fails, so the
    take can be played again."""
    state = save("Marisol", 32, (1, 18, 6, 2), Bag=[3, 3, 2])
    state["Party"][0] = monster(1, 2, 9, [0, 6, 7, 1])
    g = rider(browser, url, db, state)
    rec = Recorder(g, work / f"wild-{take}")
    g.launch(url, signed_in=True)
    ready(g)
    rec.start()
    walked = time.time()
    start = len(g.incoming)
    east = True
    while not any((m.get("Player") or {}).get("Battle") for m in g.incoming[start:]):
        assert time.time() < walked + 60, "no wild encounter in a minute"
        key, pred = ("ArrowRight", lambda p: p["X"] >= 27) if east else ("ArrowLeft", lambda p: p["X"] <= 21)
        since = len(g.incoming)
        g.page.keyboard.down(key)
        try:
            g.message(lambda m: m.get("Pos") and pred(m["Pos"]) or (m.get("Player") or {}).get("Battle"),
                      "a wild encounter", since=since, timeout=15)
        finally:
            g.page.keyboard.up(key)
        east = not east
    met = time.time()
    foe = next(m for m in g.incoming[start:] if (m.get("Player") or {}).get("Battle"))["Player"]["Battle"]["Foes"][0]
    if foe["Species"] not in FEATURED:
        print(f"Take {take}: met {foe['Species']}, not a featured monster")
        rec.stop()
        g.page.context.close()
        return None
    can_move(g)
    g.page.wait_for_timeout(500)
    rep = g.report()
    since = len(g.incoming)
    click(g, rep["moves"][0])  # Bump
    g.message(lambda m: (m.get("Result") or {}).get("Beats"), "the strike", since=since)
    can_move(g)
    hp = next(m for m in reversed(g.incoming) if (m.get("Player") or {}).get("Battle"))["Player"]["Battle"]["Foes"][0]["HP"]
    if hp <= 0:
        print(f"Take {take}: the strike knocked the wild monster out")
        rec.stop()
        g.page.context.close()
        return None
    g.page.wait_for_timeout(400)
    click(g, rep["tabs"]["Bag"])
    smoke.button_color(g, rep["bagCells"][1], GOLD, "the Bag's Grip Snare")
    g.page.wait_for_timeout(500)
    since = len(g.incoming)
    click(g, rep["bagCells"][1])
    res = g.message(lambda m: any(b["Kind"] == 5 for b in (m.get("Result") or {}).get("Beats", [])), "the Grip Snare",
                    since=since)
    if not next(b for b in res["Result"]["Beats"] if b["Kind"] == 5)["Value"] > 0:
        print(f"Take {take}: the Grip Snare missed")
        rec.stop()
        g.page.context.close()
        return None
    texts = g.read_on("the catch", until=lambda d: "caught" in d["Text"].lower() and d["Waiting"])
    g.page.wait_for_timeout(1600)
    caught = time.time()
    rec.stop()
    g.page.context.close()
    print(f"Take {take}: caught {foe['Species']} after {texts}")
    return [(rec, max(walked, met - 3), caught)]


def gym(browser, url, db, work):
    """The Electric Gym's storm-lashed boardwalk: talk to its leader and accept the challenge."""
    state = lead(save("Marisol", 32, (22, 8, 7, 3), Badges=[True, True, True, False, False, False, False]), 53, 22)
    g = rider(browser, url, db, state)
    rec = Recorder(g, work / "gym")
    g.launch(url, signed_in=True)
    ready(g)
    rec.start()
    start = time.time()
    g.page.wait_for_timeout(300)
    walk(g, "ArrowUp", lambda p: p["Y"] <= 5, "Marisol reaches the leader")
    g.page.wait_for_timeout(400)
    since = len(g.incoming)
    g.page.keyboard.press("e")
    g.offer(since)
    prompt = g.report()["prompt"]["Challenge"]
    smoke.button_color(g, prompt, GOLD, "the leader's challenge")
    g.page.wait_for_timeout(1400)
    since = len(g.incoming)
    click(g, prompt)
    g.message(lambda m: (m.get("Player") or {}).get("Battle"), "the gym battle", since=since)
    can_move(g)
    g.page.wait_for_timeout(1000)
    end = time.time()
    rec.stop()
    g.page.context.close()
    return [(rec, start, end)]


def duel(browser, url, db, work):
    """Theo walks up the beach to Marisol, who offers a duel from the nearby riders; he accepts."""
    theo = rider(browser, url, db, lead(save("Theo", 27, (0, 18, 18, 1)), 66, 24), EXTRA)
    theo.launch(url, signed_in=True)
    theo.report()
    g = rider(browser, url, db, lead(save("Marisol", 32, (0, 12, 18, 2)), 70, 24))
    rec = Recorder(g, work / "duel")
    g.launch(url, signed_in=True)
    g.message(lambda m: m.get("Nearby"), "Theo nearby")
    ready(g)
    rep = g.report()
    rec.start()
    start = time.time()
    g.page.wait_for_timeout(300)
    walk(theo, "ArrowLeft", lambda p: p["X"] <= 14, "Theo walks up")
    g.page.wait_for_timeout(500)
    click(g, rep["compact"]["menuButton"])
    smoke.button_color(g, rep["mainMenu"]["Collection"], smoke.BUTTON, "main menu")
    g.page.wait_for_timeout(400)
    click(g, rep["nearbyRows"][0])
    g.message(lambda m: m["Kind"] == 8 and m["Profile"]["Name"] == "Theo", "rider interaction")
    smoke.button_color(g, rep["riderMenu"]["Offer to Duel"], GOLD, "Offer to Duel")
    g.page.wait_for_timeout(500)
    click(g, rep["riderMenu"]["Offer to Duel"])
    theo.message(lambda m: m.get("Challenge"), "the duel invitation")
    answer(theo, 0)
    g.player(lambda p: (p.get("Battle") or {}).get("Duel"))
    can_move(g)
    g.page.wait_for_timeout(1200)
    end = time.time()
    rec.stop()
    g.page.context.close()
    theo.page.context.close()
    return [(rec, start, end)]


def encoder():
    found = subprocess.run(["ffmpeg", "-hide_banner", "-encoders"], capture_output=True, text=True, check=True).stdout
    if " libx264 " in found:
        return ["-c:v", "libx264", "-preset", "veryslow", "-tune", "animation", "-crf", "26", "-profile:v", "high"]
    if " libopenh264 " in found:
        return ["-c:v", "libopenh264", "-profile:v", "high", "-coder", "cabac", "-rc_mode", "bitrate", "-b:v", "1100k"]
    raise SystemExit("FFmpeg has no H.264 encoder (libx264 or libopenh264)")


def edit(segments, work, out):
    """Cut each segment, crossfade one into the next and encode the whole as H.264."""
    inputs, chains, offset, length = [], [], 0.0, 0.0
    for i, (rec, start, end) in enumerate(segments):
        script = work / f"segment-{i}.txt"
        script.write_text(rec.clip(start, end))
        inputs += ["-f", "concat", "-safe", "0", "-i", str(script)]
        chains.append(f"[{i}:v]fps={FPS},settb=AVTB,setpts=PTS-STARTPTS[s{i}]")
    joined = "[s0]"
    for i in range(1, len(segments)):
        length += segments[i - 1][2] - segments[i - 1][1]
        offset = length - i * FADE
        chains.append(f"{joined}[s{i}]xfade=transition=fade:duration={FADE}:offset={offset:.3f}[x{i}]")
        joined = f"[x{i}]"
    total = length + segments[-1][2] - segments[-1][1] - (len(segments) - 1) * FADE
    chains.append(f"{joined}fade=in:d=0.3,fade=out:st={total - 0.5:.3f}:d=0.5,format=yuv420p[v]")
    subprocess.run(["ffmpeg", "-hide_banner", "-loglevel", "error", "-y", *inputs, "-filter_complex", ";".join(chains),
                    "-map", "[v]", "-an", *encoder(), "-g", str(2 * FPS), "-movflags", "+faststart", str(out)], check=True)
    return total


def main():
    out = Path(sys.argv[1]) if len(sys.argv) > 1 else ROOT / "docs/screenshots"
    out.mkdir(parents=True, exist_ok=True)
    work = ROOT / "build/trailer"
    shutil.rmtree(work, ignore_errors=True)
    smoke.DISCORD = smoke.FakeDiscord()
    with TemporaryDirectory(dir=ROOT / "build") as tmp, sync_playwright() as pw:
        db = Path(tmp) / "game.db"
        child, url = smoke.start(db, smoke.free_addr())
        try:
            browser = pw.chromium.launch()
            segments, poster = town(browser, url, db, work)
            for take in range(TAKES):
                if caught := wild(browser, url, db, work, take):
                    break
                shutil.rmtree(work / f"wild-{take}")
            else:
                raise SystemExit(f"No catch in {TAKES} takes")
            segments += caught + gym(browser, url, db, work) + duel(browser, url, db, work)
        finally:
            smoke.stop(child)
    video = out / "landing-trailer.mp4"
    total = edit(segments, work, video)
    still = out / "landing-trailer.png"
    Image.open(io.BytesIO(poster)).convert("RGB").save(still, optimize=True)
    subprocess.run(["oxipng", "-q", "-o", "max", "--strip", "safe", str(still)], check=True)
    shutil.rmtree(work)
    print(f"Wrote {video} ({total:.1f} s, {video.stat().st_size // 1024} KiB) and {still} ({still.stat().st_size // 1024} KiB)")


if __name__ == "__main__":
    main()
