"""Check the battle Bag's tonic picker in the real client.

Runs the real server on a temporary database and drives the compiled WASM client in Chromium.
In a wild battle, Bag → Tonic opens a picker of the six party monsters with only the injured,
conscious ones enabled, at 390x844, 844x390 and 1280x800. Back, Escape and taps on disabled
cards send nothing and leave the tonics and the turn alone. Choosing the benched, injured
Sails heals it without sending it in, uses one tonic and the turn, and is saved.

Usage: python3 tools/tonic_smoke.py [OUTPUT_DIR]   (screenshots are tonic-*.png, default build/)
"""
import argparse
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import sync_playwright

import browser_smoke as smoke
from browser_smoke import BUTTON, DISABLED, GOLD, button_color, center
from readme_screenshots import BASE_HP, save, seed
from switch_smoke import SIZES, foe, key, party

ROOT = Path(__file__).resolve().parent.parent
ACT_ITEM, TONIC, SAILS_SLOT = 6, 2, 1


def max_hp(m):
    return BASE_HP[m["Species"]] + 4 * m["Level"]


def eligible(m):
    """The server's rule: a tonic needs an injured, conscious monster."""
    return 0 < m["HP"] < max_hp(m)


class Run:
    def __init__(self, browser, url, db, out):
        self.browser, self.url, self.db, self.out = browser, url, db, out
        self.layouts = smoke.layout_report(SIZES)

    def layout(self, g):
        return self.layouts[key(tuple(g.page.viewport_size.values()))]

    def shot(self, g, name):
        g.page.screenshot(path=str(self.out / f"tonic-{name}.png"))

    def resize(self, g, size):
        g.page.set_viewport_size({"width": size[0], "height": size[1]})
        g.page.wait_for_timeout(500)

    def bag(self, g, name):
        """Open the battle Bag and wait for its Tonic cell, the third in a wild battle."""
        g.read_until(lambda: g.pixel(*self.corner(self.layout(g)["moves"][0])) == GOLD, f"{name}: moves")
        g.tap(*center(self.layout(g)["tabs"]["Bag"]))
        g.read_until(lambda: g.pixel(*self.corner(self.layout(g)["moves"][TONIC])) == GOLD, f"{name}: Bag's Tonic")

    @staticmethod
    def corner(r):
        return r["Min"]["X"] + 4, r["Min"]["Y"] + 4

    def picker(self, g, members, name):
        """Tap Tonic, then check every card: only injured, conscious monsters can be chosen."""
        g.tap(*center(self.layout(g)["moves"][TONIC]))
        cards = self.layout(g)["tonic"]["cards"]
        first = next(i for i, m in enumerate(members) if eligible(m))
        g.read_until(lambda: g.pixel(*self.corner(cards[first])) == BUTTON, f"{name}: picker")
        for i, m in enumerate(members):
            button_color(g, cards[i], BUTTON if eligible(m) else DISABLED, f"{name}: card {i + 1}")

    def unchanged(self, g, before, tonics, turn, name):
        assert not any(i[0] == ACT_ITEM for i in g.outgoing[before:]), f"{name}: sent {g.outgoing[before:]}"
        p = smoke.export_save(self.db, self.id)
        assert p["Bag"][TONIC] == tonics and p["Turn"] == turn, f"{name}: {p['Bag']} turn {p['Turn']}"

    def run(self):
        state = save("Marisol", 32, (1, 17, 10, 3))
        state["Party"] = party()
        state["Battle"] = {"Wild": True, "Title": "Wild Pogo", "Foes": [foe(9, 2)], "Log": ["Wild Pogo appeared!"]}
        g = smoke.Game(self.browser)
        seed(g, self.url, self.db, state)
        g.launch(self.url, signed_in=True)
        self.id = g.player(lambda p: True)["ID"]
        saved = smoke.export_save(self.db, self.id)
        tonics, turn, members = saved["Bag"][TONIC], saved["Turn"], saved["Party"]
        assert tonics > 0 and members[SAILS_SLOT]["HP"] < max_hp(members[SAILS_SLOT])
        for n, size in enumerate(SIZES):
            name = key(size)
            self.resize(g, size)
            self.bag(g, name)
            before = len(g.outgoing)
            self.picker(g, members, name)
            self.shot(g, f"picker-{name}")
            # The full-HP lead and the fainted Vesper can't take a tonic.
            for slot in (0, 3):
                g.tap(*center(self.layout(g)["tonic"]["cards"][slot]))
            g.page.wait_for_timeout(300)
            # Cancel with Back, Escape, then Back again.
            if n == 1:
                g.page.keyboard.press("Escape")
            else:
                g.tap(*center(self.layout(g)["tonic"]["back"]))
            g.read_until(lambda: g.pixel(*self.corner(self.layout(g)["moves"][TONIC])) == GOLD, f"{name}: cancel returns to the Bag")
            self.unchanged(g, before, tonics, turn, f"{name}: cancelled picker")
            g.tap(*center(self.layout(g)["tabs"]["Move"]))
        self.resize(g, SIZES[0])
        self.bag(g, "heal")
        self.picker(g, members, "heal")
        since, before = len(g.incoming), len(g.outgoing)
        g.tap(*center(self.layout(g)["tonic"]["cards"][SAILS_SLOT]))
        smoke.wait(g.page, lambda: any(i[0] == ACT_ITEM for i in g.outgoing[before:]), "tonic sent")
        sent = next(i for i in g.outgoing[before:] if i[0] == ACT_ITEM)
        assert sent[1] == members[SAILS_SLOT]["ID"] << 8 | TONIC, sent
        p = g.player(lambda p: p["Turn"] == turn + 1, since=since)
        hp = members[SAILS_SLOT]["HP"]
        assert p["Party"][SAILS_SLOT]["HP"] == min(max_hp(members[SAILS_SLOT]), hp + 30), p["Party"][SAILS_SLOT]
        assert p["Bag"][TONIC] == tonics - 1 and p["Battle"] and p["Battle"]["Active"] == 0, (p["Bag"], p["Battle"])
        texts = g.read_on("tonic messages")
        assert "Used a Tonic on Sails." in texts, texts
        self.shot(g, "healed-390x844")
        saved = smoke.export_save(self.db, self.id)
        assert saved["Party"][SAILS_SLOT]["HP"] == p["Party"][SAILS_SLOT]["HP"] and saved["Bag"][TONIC] == tonics - 1
        # Back in the Bag, the picker shows the healed Sails.
        g.read_until(lambda: g.pixel(*self.corner(self.layout(g)["moves"][TONIC])) == GOLD, "Bag after the tonic")
        self.picker(g, p["Party"], "after healing")
        self.shot(g, "picker-after-390x844")
        assert not g.errors, g.errors
        g.page.context.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", nargs="?", type=Path, default=ROOT / "build")
    args = parser.parse_args()
    args.output.mkdir(parents=True, exist_ok=True)
    smoke.DISCORD = smoke.FakeDiscord()
    with TemporaryDirectory(dir=ROOT / "build") as tmp, sync_playwright() as pw:
        db = Path(tmp) / "game.db"
        child, url = smoke.start(db, smoke.free_addr())
        try:
            Run(pw.chromium.launch(), url, db, args.output).run()
        finally:
            smoke.stop(child)
    print("Passed: battle tonic picker with eligible cards only, cancel without spending, and a benched "
          "monster healed, saved and kept on the bench, at 390x844, 844x390 and 1280x800.")


if __name__ == "__main__":
    main()
