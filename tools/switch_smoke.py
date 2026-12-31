"""Check the battle's monster selection cards in the real client.

Runs the real server on a temporary database and drives the compiled WASM client in Chromium.
A six-monster party with two pairs of the same species, a fainted monster and one low on HP
opens the Swap list in wild, trainer, gym and gym rematch battles, and is forced to choose
after its lead faints. A PvP duel swaps voluntarily and after a knockout. Every card is found
where tools/layoutreport says it is drawn; fainted and active monsters are disabled, a fainted
card's HP bar is empty, taps on it send nothing, Escape and the Move tab cancel a voluntary
switch, and choosing a card sends in that monster. In the duel the list shows the duel's own
HP, which differs from the saved party until the duel ends.

Usage: python3 tools/switch_smoke.py [--before] [OUTPUT_DIR]
       Screenshots are switch-after-*.png (default build/). --before only captures the
       screens as switch-before-*.png, for comparing with a build without the cards.
"""
import argparse
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import sync_playwright

import browser_smoke as smoke
import pvp_smoke
from browser_smoke import BUTTON, DISABLED, GOLD, INK, LEAF, button_color, center
from readme_screenshots import BASE_HP, monster, save, seed

ROOT = Path(__file__).resolve().parent.parent
PORTRAIT, LANDSCAPE, DESKTOP = (390, 844), (844, 390), (1280, 800)
SIZES = [PORTRAIT, LANDSCAPE, DESKTOP]
ACT_SWITCH = 5
PUNGENT, SAILS, RIME, VESPER = 57, 51, 52, 59
EMBER = (231, 138, 108)


def party():
    """Six monsters in a fixed order: two Pungent and two Sails told apart by level and HP, a
    fainted Vesper, and a Pungent in the red."""
    full = lambda species, level: BASE_HP[species] + 4 * level
    return [monster(1, PUNGENT, 30, [0]), monster(2, SAILS, 24, [0], hp=full(SAILS, 24) * 2 // 3),
            monster(3, SAILS, 31, [0]), monster(4, VESPER, 18, [0], hp=0),
            monster(5, PUNGENT, 12, [0], hp=full(PUNGENT, 12) // 4), monster(6, RIME, 40, [0])]


def foe(species, level):
    return {"ID": 0, "Species": species, "Level": level, "HP": 4 * level + 10, "PP": [10, 10, 10, 10]}


def key(size):
    return f"{size[0]}x{size[1]}"


class Run:
    def __init__(self, browser, url, db, out, before):
        self.browser, self.url, self.db, self.out, self.before = browser, url, db, out, before
        self.layouts = smoke.layout_report(SIZES)

    def layout(self, g):
        return self.layouts[key(tuple(g.page.viewport_size.values()))]

    def shot(self, g, name):
        g.page.screenshot(path=str(self.out / f"switch-{'before' if self.before else 'after'}-{name}.png"))

    def resize(self, g, size):
        g.page.set_viewport_size({"width": size[0], "height": size[1]})
        g.page.wait_for_timeout(500)

    def rider(self, state, records=()):
        g = smoke.Game(self.browser)
        seed(g, self.url, self.db, state, records)
        g.launch(self.url, signed_in=True)
        return g

    def moves_ready(self, g, name):
        r = self.layout(g)["moves"][0]
        g.read_until(lambda: g.pixel(r["Min"]["X"] + 4, r["Min"]["Y"] + 4) == GOLD, name)

    def cards(self, g, party, active, name):
        """Read any battle messages, then wait for the selection cards and check which can be chosen."""
        g.read_on(f"{name}: messages before the selection")
        cards = self.layout(g)["switch"]
        if self.before:
            smoke.wait(g.page, lambda: g.pixel(cards[active]["Min"]["X"] + 4, cards[active]["Min"]["Y"] + 4) == DISABLED, name)
            return
        bars = self.layout(g)["switchBars"]
        for i, m in enumerate(party):
            enabled = i != active and m["HP"] > 0
            button_color(g, cards[i], BUTTON if enabled else DISABLED, f"{name}: card {i + 1}")
            # The gauge follows the bar's 15-pixel HP label; its left end is HP-colored unless the monster fainted.
            x, y = bars[i]["Min"]["X"] + 17, (bars[i]["Min"]["Y"] + bars[i]["Max"]["Y"]) // 2
            want = {INK} if m["HP"] == 0 else {LEAF, EMBER}
            if m["HP"] and m["Species"] in BASE_HP:
                want = {EMBER if 3 * m["HP"] < BASE_HP[m["Species"]] + 4 * m["Level"] else LEAF}
            assert g.pixel(x, y) in want, f"{name}: card {i + 1} bar {g.pixel(x, y)} not in {want}"
        for i in range(len(party), len(cards)):
            assert g.pixel(cards[i]["Min"]["X"] + 4, cards[i]["Min"]["Y"] + 4) != BUTTON, f"{name}: empty slot {i + 1}"

    def swap(self, g, party, active, name, duel=False):
        # Tabs are equal slots from the left; a duel has no Bag, so Swap takes its place.
        g.tap(*center(self.layout(g)["tabs"]["Bag" if duel else "Swap"]))
        self.cards(g, party, active, name)

    def refused(self, g, slot, name):
        """Tapping a disabled card sends nothing."""
        before = len(g.outgoing)
        g.tap(*center(self.layout(g)["switch"][slot]))
        g.page.wait_for_timeout(300)
        assert not any(i[0] == ACT_SWITCH for i in g.outgoing[before:]), f"{name}: a disabled card sent {g.outgoing[before:]}"

    def choose(self, g, slot, name):
        since, before = len(g.incoming), len(g.outgoing)
        g.tap(*center(self.layout(g)["switch"][slot]))
        assert smoke.wait(g.page, lambda: any(i[0] == ACT_SWITCH for i in g.outgoing[before:]), f"{name}: switch sent")
        return g.player(lambda p: p["Battle"] and p["Battle"]["Active"] == slot, since=since)

    def wild(self):
        state = save("Marisol", 32, (1, 17, 10, 3))
        state["Party"] = party()
        state["Battle"] = {"Wild": True, "Title": "Wild Vesper", "Foes": [foe(VESPER, 28)], "Log": ["Wild Vesper appeared!"]}
        g = self.rider(state)
        for size in SIZES:
            self.resize(g, size)
            self.moves_ready(g, f"wild moves at {key(size)}")
            self.swap(g, state["Party"], 0, f"wild swap at {key(size)}")
            self.shot(g, f"voluntary-wild-{key(size)}")
            if not self.before:
                self.refused(g, 3, f"fainted Vesper at {key(size)}")
                self.refused(g, 0, f"active Pungent at {key(size)}")
            g.page.keyboard.press("Escape")
            self.moves_ready(g, f"Escape cancels the swap at {key(size)}")
        self.resize(g, PORTRAIT)
        if not self.before:
            # The Move tab cancels too; then the Sails at level 31 goes in, not the level 24 one.
            self.swap(g, state["Party"], 0, "wild swap again")
            g.tap(*center(self.layout(g)["tabs"]["Move"]))
            self.moves_ready(g, "Move tab cancels the swap")
            self.swap(g, state["Party"], 0, "wild swap to Sails")
            p = self.choose(g, 2, "wild")
            assert p["Party"][2]["Level"] == 31 and [m["ID"] for m in p["Party"]] == list(range(1, 7)), p["Party"]
        assert not g.errors, g.errors
        g.page.context.close()

    def forced(self):
        """The lead holds on with 1 HP against a strong wild Rime and faints, so a replacement is due."""
        state = save("Marisol", 32, (1, 17, 10, 3))
        state["Party"] = party()
        state["Party"][0]["HP"] = 1
        state["Party"][0]["Level"] = 5
        state["Battle"] = {"Wild": True, "Title": "Wild Rime", "Foes": [foe(RIME, 45)], "Log": ["Wild Rime appeared!"]}
        g = self.rider(state)
        for _ in range(8):
            self.moves_ready(g, "wild moves before fainting")
            since = len(g.incoming)
            g.tap(*center(self.layout(g)["moves"][0]))
            p = g.player(lambda p: True, since=since)
            if p["Battle"] and p["Party"][0]["HP"] == 0:
                break
        else:
            raise AssertionError("the lead never fainted")
        live = [m | {"HP": 0} if i == 0 else m for i, m in enumerate(state["Party"])]
        for size in SIZES:
            self.resize(g, size)
            self.cards(g, live, 0, f"forced choice at {key(size)}")
            self.shot(g, f"forced-wild-{key(size)}")
        self.resize(g, PORTRAIT)
        if not self.before:
            g.page.keyboard.press("Escape")
            self.cards(g, live, 0, "Escape cannot skip a forced choice")
            self.choose(g, 5, "forced")
        assert not g.errors, g.errors
        g.page.context.close()

    def trainer(self):
        state = save("Marisol", 32, (1, 17, 10, 3))
        state["Party"] = party()
        state["Battle"] = {"Wild": False, "Title": "Trainer Dale", "Trainer": 0, "Prize": 65, "Foes": [foe(9, 4)],
                           "Log": ["Trainer Dale wants to battle!"]}
        g = self.rider(state)
        self.moves_ready(g, "trainer moves")
        self.swap(g, state["Party"], 0, "trainer swap")
        self.shot(g, "voluntary-trainer-390x844")
        if not self.before:
            self.choose(g, 5, "trainer")
        g.page.context.close()

    def gym(self, rematch):
        badges = [True] * 7 if rematch else [True, True, True, False, False, False, False]
        state = save("Marisol", 32, (22, 8, 5, 3), Badges=badges)
        state["Party"] = party()
        g = self.rider(state, records=[(3, 7, 2, 3, 4, ["W", "W", "L", "W"])] if rematch else ())
        g.can_interact()
        since = len(g.incoming)
        g.challenge(rematch)
        g.message(lambda m: (m.get("Player") or {}).get("Battle"), "gym battle", since=since)
        name = "rematch" if rematch else "gym"
        g.can_attack()
        self.swap(g, state["Party"], 0, f"{name} swap")
        self.shot(g, f"voluntary-{name}-390x844")
        if not self.before:
            self.choose(g, 2, name)
        g.page.context.close()

    def pvp(self):
        """Ana swaps voluntarily, then picks a replacement after her 1-HP lead faints."""
        a, b = smoke.Game(self.browser), smoke.Game(self.browser)
        ana = [pvp_smoke.monster(1, 9, 2, 1), pvp_smoke.monster(2, 8, 30, 159, 654),
               pvp_smoke.monster(3, 8, 22, 40), pvp_smoke.monster(4, 9, 12, 0)]
        a_id = pvp_smoke.seed(a, self.url, self.db, "Ana", {"Map": 0, "X": 6, "Y": 12}, ana)
        b_id = pvp_smoke.seed(b, self.url, self.db, "Ryan", {"Map": 0, "X": 7, "Y": 12}, [pvp_smoke.monster(1, 2, 49, 100, 917)])
        a.launch(self.url, signed_in=True)
        b.launch(self.url, signed_in=True)
        pvp_smoke.challenge(a, b, b_id)
        a.can_attack()
        b.can_attack()
        self.swap(a, ana, 0, "PvP swap", duel=True)
        self.shot(a, "pvp-voluntary-390x844")
        self.refused(a, 3, "PvP fainted card")
        a.tap(*center(self.layout(a)["tabs"]["Move"]))
        since = len(a.incoming)
        pvp_smoke.attack(a)
        pvp_smoke.attack(b)
        p = a.player(lambda p: p["Battle"] and p["Party"][0]["HP"] == 0, since=since)
        # The duel's party is live; the save keeps the lead's HP until the duel is settled.
        assert smoke.export_save(self.db, a_id)["Party"][0]["HP"] == 1
        self.cards(a, p["Party"], 0, "PvP replacement")
        self.shot(a, "pvp-forced-390x844")
        if not self.before:
            self.choose(a, 2, "PvP replacement")
        assert not a.errors and not b.errors, (a.errors, b.errors)
        a.page.context.close()
        b.page.context.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--before", action="store_true", help="only capture the screens")
    parser.add_argument("output", nargs="?", type=Path, default=ROOT / "build")
    args = parser.parse_args()
    args.output.mkdir(parents=True, exist_ok=True)
    smoke.DISCORD = smoke.FakeDiscord()
    with TemporaryDirectory(dir=ROOT / "build") as tmp, sync_playwright() as pw:
        db = Path(tmp) / "game.db"
        child, url = smoke.start(db, smoke.free_addr())
        try:
            run = Run(pw.chromium.launch(), url, db, args.output, args.before)
            run.wild()
            run.forced()
            run.trainer()
            run.gym(rematch=False)
            run.gym(rematch=True)
            run.pvp()
        finally:
            smoke.stop(child)
    print("Passed: monster selection cards in wild, trainer, gym, rematch and PvP battles, voluntary and forced, "
          "with disabled fainted and active monsters, cancellable swaps and live duel HP, at 390x844, 844x390 and 1280x800.")


if __name__ == "__main__":
    main()
