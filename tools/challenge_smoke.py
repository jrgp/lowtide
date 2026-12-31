"""Check that NPC trainer and gym battles wait for an explicit, deliberate confirmation.

Runs the real server on a temporary database and drives the compiled WASM client in Chromium.
Talks to a route trainer, a route trainer already beaten twice (a stronger rematch), a gym leader, an eligible gym rematch, a gym
rematch already won 40 times (levels far past 50, shown in the prompt and battle) and an unavailable rematch at
portrait (390x844) and landscape (844x390) phone sizes with touch and the keyboard, and at a
1280x800 desktop with the keyboard and mouse. Talking only shows the prompt; the interact press,
a held key, a quick second tap or Enter all fail to confirm; Not Now and Escape decline without
sending anything; only a later, deliberate Challenge starts the battle with its usual intro.
First checks that Dale, a patrolling trainer, visibly walks between the stops the server sends.

Usage: python3 tools/challenge_smoke.py [OUTPUT_DIR]   (screenshots npc-confirm-*.png; default build/)
"""
import json
import sys
from pathlib import Path
from tempfile import TemporaryDirectory

from PIL import ImageChops
from playwright.sync_api import sync_playwright

import browser_smoke as smoke
from browser_smoke import GOLD, button_color, center
from readme_screenshots import save, seed

ROOT = Path(__file__).resolve().parent.parent
ACT_BATTLE = 33
PORTRAIT, LANDSCAPE, DESKTOP = (390, 844), (844, 390), (1280, 800)
RECORD = (3, 7, 2, 3, 4, ["W", "W", "L", "W"])
SCENES = {
    # name: (save position and facing, extra save fields, gym records, expected answer)
    "trainer": ((1, 17, 10, 3), {}, (), "Challenge"),
    "trainer-rematch": ((1, 17, 10, 3), {"TrainerWins": {"1": 2}}, (), "Rematch"),
    "gym-leader": ((22, 8, 5, 3), {"Badges": [True, True, True, False, False, False, False]}, (), "Challenge"),
    "rematch": ((22, 8, 5, 3), {}, [RECORD], "Rematch"),
    # Forty Electric Gym rematch wins (gym rematch ID 21) put the leader far past level 50.
    "gym-rematch-climb": ((22, 8, 5, 3), {"TrainerWins": {"21": 40}}, [RECORD], "Rematch"),
    "unavailable": ((22, 8, 5, 3), {"Badges": [True, True, True, True, False, False, False]}, [RECORD], "OK"),
}
LAYOUTS = smoke.layout_report([PORTRAIT, LANDSCAPE, DESKTOP])


def key(size):
    return f"{size[0]}x{size[1]}"


class Run:
    def __init__(self, browser, url, db, out):
        self.browser, self.url, self.db, self.out = browser, url, db, out

    def open(self, scene, size):
        where, extra, records, _ = SCENES[scene]
        mobile = size != DESKTOP
        g = smoke.Game(self.browser, mobile=mobile)
        g.page.set_viewport_size({"width": size[0], "height": size[1]})
        seed(g, self.url, self.db, save("Marisol", 32, where, **extra), records)
        g.launch(self.url, signed_in=True)
        if where[0] == 1:
            # Dale patrols; once home he stays put while the rider below faces him.
            smoke.wait(g.page, lambda: g.npc(0) == (17, 9), "Dale back home", timeout=30)
        interact = LAYOUTS[key(size)]["interact" if mobile else "compact"]
        button_color(g, interact if mobile else interact["interact"], GOLD, f"{scene} overworld at {key(size)}")
        return g

    def interact(self, g, size, *, hold=False):
        """Ask the trainer ahead, by tapping Interact on phones or pressing E on the desktop."""
        since = len(g.incoming)
        if size == DESKTOP or hold:
            g.page.keyboard.down("e")
            if not hold:
                g.page.keyboard.up("e")
        else:
            g.tap(*center(LAYOUTS[key(size)]["interact"]))
        offer = g.offer(since)
        assert set(offer) <= {"Map", "NPC", "Name", "Role", "Greeting", "Monsters", "MinLevel", "MaxLevel", "Rematch", "Reason"}, \
            f"the offer reveals only the team's size and levels: {offer}"
        return offer, since

    def no_battle(self, g, since, why):
        g.page.wait_for_timeout(250)
        assert not any((m.get("Player") or {}).get("Battle") for m in g.incoming[since:]), why

    def unsent(self, g, before, why):
        assert not any(i[0] == ACT_BATTLE for i in g.outgoing[before:]), why

    def shown(self, g, label, what):
        """Wait until the prompt shows with label focused, as the default is."""
        button_color(g, g.prompt(label), GOLD, what)

    def accepted(self, g, since, size, scene):
        battle = g.message(lambda m: (m.get("Player") or {}).get("Battle"), f"{scene} battle at {key(size)}", since=since)
        assert any(i[0] == ACT_BATTLE for i in g.outgoing), "the battle started without a confirm"
        g.page.wait_for_timeout(350)
        g.page.screenshot(path=str(self.out / f"npc-confirm-intro-{scene}-{key(size)}.png"))
        return battle["Player"]["Battle"]

    def touch(self, scene, size):
        """Phones: the Interact tap shows the prompt; a quick second tap and Not Now do nothing."""
        g = self.open(scene, size)
        label = SCENES[scene][3]
        target = center(g.prompt(label))
        offer, since = self.interact(g, size)
        if label == "OK":
            assert offer["Reason"] and "Monsters" not in offer, offer
            self.shown(g, "OK", f"unavailable {scene} offers only OK at {key(size)}")
            g.page.wait_for_timeout(300)
            g.page.screenshot(path=str(self.out / f"npc-confirm-{scene}-{key(size)}.png"))
            g.page.wait_for_timeout(300)
            before = len(g.outgoing)
            g.tap(*center(g.prompt("OK")))
            button_color(g, LAYOUTS[key(size)]["interact"], GOLD, "OK returns to exploring")
            self.unsent(g, before, "OK sent a battle")
            self.no_battle(g, since, "an unavailable battle started")
            g.page.context.close()
            return
        assert offer["Greeting"] and offer["Monsters"] > 0 and offer["MinLevel"] <= offer["MaxLevel"], offer
        assert bool(offer.get("Rematch")) == (label == "Rematch"), offer
        if scene == "trainer-rematch":
            assert offer["MinLevel"] >= 4 + 2 * 3, f"two wins raise Dale's level 4 team by 6-10: {offer}"
        if scene == "gym-rematch-climb":
            assert 51 + 40 * 3 <= offer["MinLevel"] <= 51 + 40 * 5 and offer["Monsters"] == 6, \
                f"forty wins raise the level 51 rematch by 120-200: {offer}"
        before = len(g.outgoing)
        g.tap(*target)  # Straight after the Interact tap, like a double tap.
        g.page.wait_for_timeout(100)
        self.unsent(g, before, "a quick second tap confirmed")
        self.shown(g, label, f"{scene} prompt survives a quick second tap and focuses {label} at {key(size)}")
        g.page.wait_for_timeout(500)
        g.page.screenshot(path=str(self.out / f"npc-confirm-{scene}-{key(size)}.png"))
        g.tap(*center(g.prompt("Not Now")))
        button_color(g, LAYOUTS[key(size)]["interact"], GOLD, "Not Now returns to exploring")
        self.unsent(g, before, "Not Now sent a battle")
        self.no_battle(g, since, "declining started a battle")

        offer, since = self.interact(g, size)
        self.shown(g, label, "the prompt opens again")
        g.page.wait_for_timeout(500)
        g.tap(*center(g.prompt(label)))
        battle = self.accepted(g, since, size, scene)
        if scene == "gym-rematch-climb":
            levels = [f["Level"] for f in battle["Foes"]]
            assert levels == list(range(offer["MinLevel"], offer["MaxLevel"] + 1)), (levels, offer)
            g.can_attack()  # Read the intro, to the battle menu with the foe's card and level.
            g.page.screenshot(path=str(self.out / f"npc-confirm-battle-{scene}-{key(size)}.png"))
        assert not g.errors, g.errors
        g.page.context.close()

    def keyboard(self, scene, size):
        """Keyboard: the E press that talks, a held E and a quick Enter never confirm; Escape declines."""
        g = self.open(scene, size)
        kb = g.page.keyboard
        label = SCENES[scene][3]
        offer, since = self.interact(g, size, hold=True)
        if label == "OK":
            self.shown(g, "OK", f"unavailable {scene} at {key(size)}")
            g.page.wait_for_timeout(600)
            kb.press("Enter")  # E is still held, so this does nothing yet.
            g.page.wait_for_timeout(150)
            self.shown(g, "OK", "a held E keeps the prompt")
            g.page.screenshot(path=str(self.out / f"npc-confirm-{scene}-{key(size)}.png"))
            kb.up("e")
            kb.press("Enter")
            self.closed(g, size)
            self.no_battle(g, since, "an unavailable battle started")
            g.page.context.close()
            return
        self.shown(g, label, f"{scene} prompt focuses {label} at {key(size)}")
        before = len(g.outgoing)
        g.page.wait_for_timeout(600)
        kb.press("Enter")  # Armed by time, but E from the talk is still held.
        g.page.wait_for_timeout(150)
        self.unsent(g, before, "a held interact key confirmed")
        kb.up("e")
        kb.press("ArrowLeft")
        self.shown(g, "Not Now", "arrows move the focus")
        kb.press("Tab")
        self.shown(g, label, "Tab moves the focus")
        kb.press("m")
        g.page.wait_for_timeout(200)
        self.shown(g, label, "the atlas and fast travel stay closed during a challenge")
        g.page.screenshot(path=str(self.out / f"npc-confirm-{scene}-{key(size)}.png"))
        kb.press("Escape")
        self.closed(g, size)
        self.unsent(g, before, "Escape sent a battle")
        self.no_battle(g, since, "Escape started a battle")

        offer, since = self.interact(g, size)
        before = len(g.outgoing)
        g.page.wait_for_timeout(60)  # One frame for the client to show the prompt.
        kb.press("Enter")  # Too soon after the prompt appeared.
        g.page.wait_for_timeout(100)
        self.unsent(g, before, "a quick Enter confirmed")
        self.shown(g, label, "the prompt survives a quick Enter")
        g.page.wait_for_timeout(500)
        if size == DESKTOP:
            g.page.mouse.click(*g.xy(*center(g.prompt(label))))
        else:
            kb.press("Space")
        self.accepted(g, since, size, scene)
        assert sum(i[0] == ACT_BATTLE for i in g.outgoing[before:]) == 1, "one confirm per answer"
        assert not g.errors, g.errors
        g.page.context.close()

    def patrol(self, size):
        """Dale walks his patrol in the real client: shots differ where he left and arrived."""
        mobile = size != DESKTOP
        g = smoke.Game(self.browser, mobile=mobile)
        g.page.set_viewport_size({"width": size[0], "height": size[1]})
        seed(g, self.url, self.db, save("Marisol", 32, (1, 17, 10, 0)))
        g.launch(self.url, signed_in=True)

        def stop(x, y, name):
            smoke.wait(g.page, lambda: g.npc(0) == (x, y), name, timeout=30)
            g.page.wait_for_timeout(700)  # Let the client finish drawing the last step.
            return g.shot(), g.shot()

        far, far2 = stop(14, 7, "Dale at his far corner")
        since = len(g.incoming)
        g.message(lambda m: m.get("NPCs"), "Dale walking", since=since, timeout=10)
        g.page.wait_for_timeout(150)
        g.page.screenshot(path=self.out / f"npc-patrol-walking-{key(size)}.png")
        home, home2 = stop(17, 9, "Dale home again")
        g.page.screenshot(path=self.out / f"npc-patrol-home-{key(size)}.png")
        moved = ImageChops.difference(far, home).convert("L").point(lambda v: 255 if v > 24 else 0)
        idle = ImageChops.lighter(ImageChops.difference(far, far2), ImageChops.difference(home, home2))
        moved = ImageChops.subtract(moved, idle.convert("L").point(lambda v: 255 if v else 0))
        changed = moved.histogram()[255]
        assert changed > 150, f"Dale's walk barely changed the screen at {key(size)}: {changed} pixels"
        if size == PORTRAIT:
            # The Local map marks Dale where he stands, not at his home tile.
            g.page.keyboard.press("m")
            menu = g.report()["menu"]
            g.tap(menu["Min"]["X"] + 98, menu["Min"]["Y"] + 17)  # Local
            trainers = lambda: json.loads(g.page.evaluate("lowtidePanel()")).get("Trainers") or {}
            smoke.wait(g.page, lambda: trainers().get("Dale") == [17, 9], "Dale's Local map marker at home")
            smoke.wait(g.page, lambda: trainers().get("Dale") == [14, 7], "Dale's marker follows his patrol", timeout=30)
        assert not g.errors, g.errors
        g.page.context.close()

    def closed(self, g, size):
        interact = LAYOUTS[key(size)]["interact" if size != DESKTOP else "compact"]
        button_color(g, interact if size != DESKTOP else interact["interact"], GOLD, "the prompt closed")


def main():
    out = Path(sys.argv[1]) if len(sys.argv) > 1 else ROOT / "build"
    out.mkdir(parents=True, exist_ok=True)
    smoke.DISCORD = smoke.FakeDiscord()
    with TemporaryDirectory(dir=ROOT / "build") as tmp, sync_playwright() as pw:
        db = Path(tmp) / "game.db"
        child, url = smoke.start(db, smoke.free_addr())
        try:
            run = Run(pw.chromium.launch(), url, db, out)
            run.patrol(PORTRAIT)
            run.patrol(DESKTOP)
            for scene in SCENES:
                run.touch(scene, PORTRAIT)
                run.keyboard(scene, LANDSCAPE)
                run.keyboard(scene, DESKTOP)
        finally:
            smoke.stop(child)
    print("Passed: Dale visibly walks his patrol at 390x844 and 1280x800; trainer, trainer rematch, gym leader, rematch, climbing gym rematch and unavailable prompts at 390x844 (touch), 844x390 and "
          "1280x800 (keyboard and mouse) wait for a deliberate confirmation and decline without a battle.")


if __name__ == "__main__":
    main()
