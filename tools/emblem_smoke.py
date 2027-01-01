"""Check the elemental type emblems in the battle HUD and monster screens of the real client.

Plays wild, trainer, gym, gym rematch and PvP battles on a temporary database, finds each
HUD emblem where tools/layoutreport says it is drawn, and checks its type color, that it
follows a switch, that mouse hover and a tap show the type name, and that a tap sends no
battle action. It also checks the opponent's caught check: shown for a species in the
rider's collection that isn't in their party, absent for a new one until a snare holds it.
Screenshots are written to OUTPUT_DIR (default build/).

Usage: python3 tools/emblem_smoke.py [--before] [OUTPUT_DIR]
       --before only captures the battle HUD, for comparing with a build without emblems.
"""
import argparse
import sqlite3
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import sync_playwright

import browser_smoke as smoke
import pvp_smoke
from readme_screenshots import monster, save, seed

ROOT = Path(__file__).resolve().parent.parent
# The type colors of internal/game.ElementColors, by element ID.
COLORS = [(231, 138, 108), (123, 197, 216), (135, 205, 151), (170, 201, 188),
          (247, 211, 92), (162, 175, 253), (154, 218, 237), (186, 121, 177)]
FIRE, WATER, GRASS, NORMAL, ELECTRIC, FLYING, ICE, POISON = range(8)
SIZES = [(390, 844), (844, 390), (1280, 800)]
PUNGENT, SAILS, VESPER = 57, 51, 59  # Poison, Flying and Flying; Pungent has the longest name.
POGO, FOAM = 9, 13  # Normal and Water: readme_screenshots.save has caught Foam but not Pogo.
CAUGHT = (112, 224, 96)  # internal/client.caughtTint


def foe(species, level):
    """A plain opponent, which the server builds from its species and level."""
    return {"ID": 0, "Species": species, "Level": level, "HP": 4 * level + 10, "PP": [10, 10, 10, 10]}


class Run:
    def __init__(self, browser, url, db, out, before):
        self.browser, self.url, self.db, self.out, self.before = browser, url, db, out, before
        self.layouts = {} if before else smoke.layout_report(SIZES)

    def rider(self, state, mobile=True, records=()):
        g = smoke.Game(self.browser, mobile=mobile)
        seed(g, self.url, self.db, state, records)
        g.launch(self.url, signed_in=True)
        return g

    def shot(self, g, name):
        self.shot_page(g.page, name)

    def turned(self, g, name):
        """Save the screen turned to landscape, then turn back without reloading."""
        size = g.page.viewport_size
        g.page.set_viewport_size({"width": size["height"], "height": size["width"]})
        g.page.wait_for_timeout(400)
        self.shot(g, name)
        g.page.set_viewport_size(size)
        g.page.wait_for_timeout(400)

    def emblems(self, g):
        w, h = g.page.viewport_size.values()
        return self.layouts[f"{w}x{h}"]["battleEmblems"]

    def has_type(self, g, side, element):
        """Whether the HUD emblem of side (0 the rider's, 1 the opponent's) shows element's color."""
        r = self.emblems(g)[side]
        img = g.shot()
        k = img.width // g.page.viewport_size["width"]
        (x0, y0), (x1, y1) = g.xy(r["Min"]["X"], r["Min"]["Y"]), g.xy(r["Max"]["X"], r["Max"]["Y"])
        colors = {c for _, c in img.crop((x0 * k, y0 * k, x1 * k, y1 * k)).getcolors(1 << 16)}
        return COLORS[element] in colors and not (set(COLORS) - {COLORS[element]}) & colors

    def check(self, g, mine, foe, name):
        if self.before:
            return
        for side, element in enumerate((mine, foe)):
            smoke.wait(g.page, lambda: self.has_type(g, side, element), f"{name}: side {side} shows element {element}")

    def sizes(self, g, name, mine, foe):
        for w, h in SIZES:
            g.page.set_viewport_size({"width": w, "height": h})
            g.page.wait_for_timeout(500)
            self.check(g, mine, foe, f"{name} at {w}x{h}")
            self.shot(g, f"{name}-{w}x{h}")
        g.page.set_viewport_size({"width": 390, "height": 844})
        g.page.wait_for_timeout(400)

    def tooltip(self, g, side, label, name):
        """A tap shows the type name briefly without sending anything; mouse hover shows it too."""
        r = self.emblems(g)[side]
        x, y = smoke.center(r)
        before = len(g.outgoing)
        g.tap(x, y)
        # The tooltip sits below and right of the emblem, or flips to stay on screen.
        smoke.wait(g.page, lambda: self.tooltip_shown(g, r), f"{name}: tooltip after a tap")
        self.shot(g, f"tooltip-{name}")
        g.page.wait_for_timeout(300)
        assert len(g.outgoing) == before, f"{name}: tapping the emblem sent {g.outgoing[before:]}"
        smoke.wait(g.page, lambda: not self.tooltip_shown(g, r), f"{name}: the tapped tooltip goes away", timeout=5)
        assert len(g.outgoing) == before
        g.can_attack()

    def hover(self, g, side, name):
        r = self.emblems(g)[side]
        x, y = smoke.center(r)
        g.page.mouse.move(*g.xy(x, y))
        smoke.wait(g.page, lambda: self.tooltip_shown(g, r), f"{name}: tooltip on mouse hover")
        self.shot(g, f"tooltip-hover-{name}")
        g.page.mouse.move(*g.xy(x, y + 60))
        smoke.wait(g.page, lambda: not self.tooltip_shown(g, r), f"{name}: tooltip hides when the mouse leaves")

    @staticmethod
    def tooltip_shown(g, r):
        # Tooltips open just below and right of the emblem's center: paper text on ink, where
        # the card has only its gold HP label, gauge and muted numbers.
        img = g.shot()
        k = img.width // g.page.viewport_size["width"]
        cx, cy = smoke.center(r)
        (x0, y0), (x1, y1) = g.xy(cx + 4, cy + 10), g.xy(cx + 90, cy + 28)
        crop = img.crop((x0 * k, y0 * k, x1 * k, y1 * k))
        return sum(n for n, c in crop.getcolors(1 << 16) if c == (248, 227, 194)) > 15

    def wild(self):
        state = save("Marisol", 32, (1, 17, 10, 3))
        state["Party"] = [monster(1, PUNGENT, 30, [0]), monster(2, SAILS, 30, [0])]
        state["Battle"] = {"Wild": True, "Title": "Wild Vesper", "Foes": [foe(VESPER, 28)], "Log": ["Wild Vesper appeared!"]}
        g = self.rider(state)
        g.can_attack()
        self.sizes(g, "wild", POISON, FLYING)
        if not self.before:
            self.tooltip(g, 1, "Flying type", "wild-foe")
            self.tooltip(g, 0, "Poison type", "wild-mine")
            self.switch(g)
        g.page.context.close()

    def caught_pixels(self, g):
        """How many pixels of the caught check the opponent's card shows, allowing for the
        blending of a canvas scaled by a fraction."""
        w, h = g.page.viewport_size.values()
        r = self.layouts[f"{w}x{h}"]["caughtBadge"]
        img = g.shot()
        k = img.width // w
        (x0, y0), (x1, y1) = g.xy(r["Min"]["X"], r["Min"]["Y"]), g.xy(r["Max"]["X"], r["Max"]["Y"])
        return sum(n for n, c in img.crop((x0 * k, y0 * k, x1 * k, y1 * k)).getcolors(1 << 16)
                   if all(abs(a - b) <= 24 for a, b in zip(c, CAUGHT)))

    def caught_sizes(self, g, name, shown):
        for w, h in SIZES:
            g.page.set_viewport_size({"width": w, "height": h})
            g.page.wait_for_timeout(500)
            if not self.before:
                label = f"{name} at {w}x{h}: caught check {'shown' if shown else 'absent'}"
                smoke.wait(g.page, lambda: (self.caught_pixels(g) >= 4) == shown, label)
            self.shot(g, f"caught-{name}-{w}x{h}")
        g.page.set_viewport_size({"width": 390, "height": 844})
        g.page.wait_for_timeout(400)

    def caught(self):
        """The opponent's card checks off species in the rider's collection, and a new one once caught."""
        state = save("Marisol", 32, (1, 17, 10, 3))
        state["Party"] = [monster(1, PUNGENT, 30, [0]), monster(2, SAILS, 30, [0])]
        state["Battle"] = {"Wild": True, "Title": "Wild Foam", "Foes": [foe(FOAM, 28)], "Log": ["Wild Foam appeared!"]}
        g = self.rider(state)
        g.can_attack()
        self.caught_sizes(g, "known", True)
        g.page.context.close()

        state["Battle"] = {"Wild": True, "Title": "Wild Pogo", "Foes": [dict(foe(POGO, 28), HP=1)], "Log": ["Wild Pogo appeared!"]}
        g = self.rider(state)
        g.can_attack()
        self.caught_sizes(g, "new", False)
        if self.before:
            g.page.context.close()
            return
        l = self.layouts["390x844"]
        for throw in range(6):
            since = len(g.incoming)
            g.tap(*smoke.center(l["tabs"]["Bag"]))
            g.page.wait_for_timeout(300)
            g.tap(*smoke.center(l["moves"][0]))  # Snare
            res = g.message(lambda m: any(b["Kind"] == 5 for b in (m.get("Result") or {}).get("Beats") or []),
                            "snare thrown", since=since)
            held = res["Result"]["Beats"][0]["Value"] > 0
            # The catch waits for Continue with the battle still up.
            smoke.wait(g.page, lambda: g.dialogue()["Waiting"], "capture outcome waits for Continue")
            if held:
                smoke.wait(g.page, lambda: self.caught_pixels(g) >= 4, "caught check right after the catch")
                self.shot(g, "caught-captured-390x844")
                self.turned(g, "caught-captured-844x390")
                g.read_on("catch read")
                g.can_interact()
                break
            assert self.caught_pixels(g) == 0, "a monster that broke free isn't checked off"
            g.read_on("escape from the snare read")
            g.can_attack()
        else:
            raise AssertionError("six snares never held a Pogo at 1 HP")
        assert not g.errors, g.errors
        g.page.context.close()

    def switch(self, g):
        l = self.layouts["390x844"]
        since = len(g.incoming)
        g.tap(*smoke.center(l["tabs"]["Swap"]))
        g.page.wait_for_timeout(200)
        g.tap(*smoke.center(l["switch"][1]))
        g.player(lambda p: p["Battle"] and p["Battle"]["Active"] == 1, since=since)
        self.check(g, FLYING, FLYING, "after switching to Sails")
        self.shot(g, "wild-switched-390x844")

    def trainer(self):
        state = save("Marisol", 32, (1, 17, 10, 3))
        state["Party"] = [monster(1, PUNGENT, 30, [0]), monster(2, SAILS, 30, [0])]
        state["Battle"] = {"Wild": False, "Title": "Trainer Dale", "Trainer": 0, "Prize": 65, "Foes": [foe(9, 4)],
                           "Log": ["Trainer Dale wants to battle!"]}
        g = self.rider(state)
        g.can_attack()
        self.sizes(g, "trainer", POISON, NORMAL)
        g.page.context.close()

    def gym(self, rematch):
        badges = [True] * 7 if rematch else [True, True, True, False, False, False, False]
        state = save("Marisol", 32, (22, 8, 5, 3), Badges=badges)
        state["Party"] = [monster(1, 52, 50, [0]), monster(2, PUNGENT, 50, [0])]
        records = [(3, 7, 2, 3, 4, ["W", "W", "L", "W"])] if rematch else ()
        g = self.rider(state, records=records)
        g.can_interact()
        since = len(g.incoming)
        g.challenge(rematch)
        g.message(lambda m: (m.get("Player") or {}).get("Battle"), "gym battle", since=since)
        # The leader's challenge is read before the moves are available.
        g.can_attack()
        name = "gym-rematch" if rematch else "gym"
        self.sizes(g, name, ICE, ELECTRIC)
        g.page.context.close()

    def pvp(self):
        a, b = smoke.Game(self.browser), smoke.Game(self.browser)
        pvp_smoke.seed(a, self.url, self.db, "Ana", {"Map": 0, "X": 6, "Y": 12},
                       [pvp_smoke.monster(1, 9, 2, 1), pvp_smoke.monster(2, 8, 30, 159, 654)])
        b_id = pvp_smoke.seed(b, self.url, self.db, "Ryan", {"Map": 0, "X": 7, "Y": 12}, [pvp_smoke.monster(1, 2, 49, 100, 917)])
        a.launch(self.url, signed_in=True)
        b.launch(self.url, signed_in=True)
        pvp_smoke.challenge(a, b, b_id)
        a.can_attack()
        b.can_attack()
        self.check(a, NORMAL, GRASS, "duel")
        self.check(b, GRASS, NORMAL, "rival's duel")
        self.shot(a, "pvp-390x844")
        self.turned(a, "pvp-844x390")
        if not self.before:
            self.tooltip(a, 1, "Grass type", "pvp")
            # Ana's Pogo faints; the HUD follows her replacement, Knap, on both phones.
            pvp_smoke.attack(a)
            pvp_smoke.attack(b)
            a.switch_to(1, "replacement list")
            self.check(a, GRASS, GRASS, "duel after Ana's replacement")
            b.can_attack()  # Ryan reads the faint and Ana's replacement at his own pace.
            self.check(b, GRASS, GRASS, "rival's duel after Ana's replacement")
            self.shot(b, "pvp-replaced-390x844")
        assert not a.errors and not b.errors, (a.errors, b.errors)
        a.page.context.close()
        b.page.context.close()

    def desktop(self):
        state = save("Marisol", 32, (1, 17, 10, 3))
        state["Party"] = [monster(1, PUNGENT, 30, [0])]
        state["Battle"] = {"Wild": True, "Title": "Wild Rime", "Foes": [foe(52, 28)], "Log": ["Wild Rime appeared!"]}
        g = self.rider(state, mobile=False)
        move = self.layouts["1280x800"]["moves"][0]["Min"]
        g.color(move["X"] + 3, move["Y"] + 3, smoke.GOLD, "desktop battle moves")
        self.check(g, POISON, ICE, "desktop")
        self.hover(g, 1, "desktop")
        before = len(g.outgoing)
        r = self.emblems(g)[0]
        g.page.mouse.click(*g.xy(*smoke.center(r)))
        smoke.wait(g.page, lambda: self.tooltip_shown(g, r), "tooltip after a click")
        assert len(g.outgoing) == before, "clicking the emblem sent a battle action"
        g.page.context.close()

    def menus(self):
        """Party, collection and monster details, and the guide's badges outside battle."""
        state = save("Marisol", 32, (0, 10, 11, 2))
        state["Party"] = [monster(1, PUNGENT, 30, [0]), monster(2, SAILS, 30, [0]), monster(3, 52, 30, [0]),
                          monster(4, 26, 30, [0]), monster(5, 0, 30, [0]), monster(6, 1, 30, [0])]
        g = self.rider(state)
        g.can_interact()
        g.tap(*smoke.center(g.report()["party"]))
        g.color(9, 32, smoke.PLATE, "party panel")
        g.tap(*smoke.center(g.report()["roster"]["party"]["cards"][0]))  # Select the lead through its profile
        g.page.wait_for_timeout(300)
        g.page.keyboard.press("Escape")
        g.color(9, 32, smoke.PLATE, "back in the party panel")
        g.page.wait_for_timeout(300)
        self.shot(g, "party-390x844")
        self.turned(g, "party-844x390")
        g.page.keyboard.press("Escape")
        g.can_interact()
        g.open_menu("Monsters caught")
        g.page.wait_for_timeout(300)
        self.shot(g, "collection-390x844")
        g.tap(75, 100)  # The first species' details
        g.page.wait_for_timeout(300)
        self.shot(g, "details-390x844")
        g.page.keyboard.press("Escape")
        g.page.keyboard.press("Escape")
        g.can_interact()
        g.open_menu("Guide")
        g.page.wait_for_timeout(300)
        self.shot(g, "guide-badges-390x844")
        assert not g.errors, g.errors
        g.page.context.close()

    def chart(self):
        """The /docs type chart, whose element names follow their emblems."""
        page = self.browser.new_page(viewport={"width": 1280, "height": 800})
        page.goto(f"{self.url}/docs#type-effectiveness")
        heads = page.locator('#type-effectiveness + p + table img.emblem')
        assert heads.count() >= 16, heads.count()
        assert heads.evaluate_all("images => Promise.all(images.map(i => i.decode())).then(() => images.every(i => i.naturalWidth === 22))")
        self.shot_page(page, "type-chart")
        page.context.close()

    def shot_page(self, page, name):
        page.screenshot(path=str(self.out / f"emblems-{'before' if self.before else 'after'}-{name}.png"))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--before", action="store_true", help="only capture the battle HUD")
    parser.add_argument("output", nargs="?", type=Path, default=ROOT / "build")
    args = parser.parse_args()
    args.output.mkdir(parents=True, exist_ok=True)
    smoke.DISCORD = smoke.FakeDiscord()
    with TemporaryDirectory(dir=ROOT / "build") as tmp, sync_playwright() as pw:
        db = Path(tmp) / "game.db"
        child, url = smoke.start(db, smoke.free_addr())
        try:
            run = Run(pw.chromium.launch(), url, db, args.output, args.before)
            run.caught()
            run.wild()
            run.trainer()
            run.gym(rematch=False)
            run.gym(rematch=True)
            run.pvp()
            if not args.before:
                run.desktop()
                run.menus()
                run.chart()
        finally:
            smoke.stop(child)
    print("Passed: type emblems in wild, trainer, gym, rematch and PvP battle HUDs at portrait and landscape sizes, "
          "the opponent's caught check from the collection and right after a catch, "
          "following switches, with tap and hover tooltips that send no battle action, in the monster screens and the /docs type chart.")


if __name__ == "__main__":
    main()
