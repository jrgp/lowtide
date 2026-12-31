"""Check the Tonic and the Buff Tonic in the real client.

Runs the real server on a temporary database and drives the compiled WASM client in Chromium.
In a wild battle, Bag → Tonic opens a picker of the six party monsters with only the injured,
conscious ones enabled, at 390x844, 844x390 and 1280x800. Back, Escape and taps on disabled
cards send nothing and leave the tonics and the turn alone. Choosing the benched, injured
Sails heals it by 30 without sending it in, uses one tonic and the turn, and is saved; Bag →
Buff Tonic then restores another benched monster's whole HP. Outside battle, a rider buys Buff
Tonics at the shop for $500 each, sees them in the Bag, and uses one from a monster's profile
for full HP; a Tonic there still heals exactly 30.

Usage: python3 tools/tonic_smoke.py [OUTPUT_DIR]   (screenshots are tonic-*.png, default build/)
"""
import argparse
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import sync_playwright

import browser_smoke as smoke
from browser_smoke import BUTTON, DISABLED, GOLD, button_color, center
from party_smoke import panel
from readme_screenshots import BASE_HP, save, seed
from switch_smoke import SIZES, foe, key, party

ROOT = Path(__file__).resolve().parent.parent
ACT_ITEM, ACT_BUY, TONIC, BUFF, SAILS_SLOT, LOW_SLOT = 6, 8, 2, 3, 1, 4
BUFF_GOLD = (242, 193, 61)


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
        g.read_until(lambda: g.pixel(*self.corner(self.layout(g)["bagCells"][TONIC])) == GOLD, f"{name}: Bag's Tonic")

    @staticmethod
    def corner(r):
        return r["Min"]["X"] + 4, r["Min"]["Y"] + 4

    def picker(self, g, members, name, item=TONIC):
        """Tap the healing item, then check every card: only injured, conscious monsters can be chosen."""
        g.tap(*center(self.layout(g)["bagCells"][item]))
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
        state["Bag"] = [6, 2, 3, 1]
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
            button_color(g, self.layout(g)["bagCells"][BUFF], GOLD, f"{name}: Bag's Buff Tonic")
            self.shot(g, f"bag-{name}")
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
            g.read_until(lambda: g.pixel(*self.corner(self.layout(g)["bagCells"][TONIC])) == GOLD, f"{name}: cancel returns to the Bag")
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
        g.read_until(lambda: g.pixel(*self.corner(self.layout(g)["bagCells"][TONIC])) == GOLD, "Bag after the tonic")
        self.picker(g, p["Party"], "after healing")
        self.shot(g, "picker-after-390x844")
        g.tap(*center(self.layout(g)["tonic"]["back"]))

        # The Buff Tonic's picker restores the low benched monster's whole HP.
        g.read_until(lambda: g.pixel(*self.corner(self.layout(g)["bagCells"][BUFF])) == GOLD, "Bag's Buff Tonic")
        self.picker(g, p["Party"], "Buff Tonic", BUFF)
        self.shot(g, "buff-picker-390x844")
        since, before, turn = len(g.incoming), len(g.outgoing), p["Turn"]
        g.tap(*center(self.layout(g)["tonic"]["cards"][LOW_SLOT]))
        smoke.wait(g.page, lambda: any(i[0] == ACT_ITEM for i in g.outgoing[before:]), "Buff Tonic sent")
        sent = next(i for i in g.outgoing[before:] if i[0] == ACT_ITEM)
        assert sent[1] == members[LOW_SLOT]["ID"] << 8 | BUFF, sent
        p = g.player(lambda p: p["Turn"] == turn + 1, since=since)
        low = p["Party"][LOW_SLOT]
        assert low["HP"] == max_hp(low) > members[LOW_SLOT]["HP"] + 30, low
        assert p["Bag"][BUFF] == 0 and p["Bag"][TONIC] == tonics - 1 and p["Battle"]["Active"] == 0, p["Bag"]
        texts = g.read_on("Buff Tonic messages")
        assert any(t.startswith("Used a Buff Tonic on ") for t in texts), texts
        saved = smoke.export_save(self.db, self.id)
        assert saved["Party"][LOW_SLOT]["HP"] == low["HP"] and saved["Bag"][BUFF] == 0, saved["Bag"]
        # With none left, the Bag's Buff Tonic can't be chosen.
        g.read_until(lambda: g.pixel(*self.corner(self.layout(g)["bagCells"][TONIC])) == GOLD, "Bag after the Buff Tonic")
        button_color(g, self.layout(g)["bagCells"][BUFF], DISABLED, "no Buff Tonics left")
        assert not g.errors, g.errors
        g.page.context.close()

    def overworld(self):
        """Buy Buff Tonics, see them in the Bag, and use one and a Tonic from profiles."""
        state = save("Marisol", 32, (29, 4, 3, 3), Money=1100, Bag=[6, 2, 3])
        state["Party"] = party()
        state["Party"][SAILS_SLOT]["HP"] = 20
        g = smoke.Game(self.browser)
        seed(g, self.url, self.db, state)
        g.launch(self.url, signed_in=True)
        player = g.player(lambda p: True)
        assert player["Bag"] == [6, 2, 3, 0], f"a save without Buff Tonics loads with none: {player['Bag']}"
        g.can_interact()
        g.interact()
        g.message(lambda m: (m.get("Result") or {}).get("Panel") == "shop", "shop opened")
        buy = g.report()["shopBuy"][BUFF]
        for money, owned in ((600, 1), (100, 2)):
            button_color(g, buy, GOLD, f"Buff Tonic affordable with ${money + 500}")
            since, before = len(g.incoming), len(g.outgoing)
            g.tap(*center(buy))
            res = g.message(lambda m: (m.get("Result") or {}).get("Text") == "Bought Buff Tonic.", "bought", since=since)
            assert res["Player"]["Money"] == money and res["Player"]["Bag"][BUFF] == owned, res["Player"]
            assert [i[:2] for i in g.outgoing[before:] if i[0] == ACT_BUY] == [[ACT_BUY, BUFF]], g.outgoing[before:]
        button_color(g, buy, DISABLED, "$100 can't buy a Buff Tonic")
        before = len(g.outgoing)
        g.tap(*center(buy))
        g.page.wait_for_timeout(300)
        assert not any(i[0] == ACT_BUY for i in g.outgoing[before:]), "a disabled Buy sent a purchase"
        self.shot(g, "shop-390x844")
        g.page.keyboard.press("Escape")
        smoke.wait(g.page, lambda: panel(g)["Panel"] == "", "shop closed")

        g.tap(*center(g.report()["bag"]))
        smoke.wait(g.page, lambda: panel(g)["Panel"] == "bag", "Bag opened")
        icon = g.report()["bagIcons"][BUFF]
        x, y = icon["Min"]["X"] + 10, icon["Min"]["Y"] + 11
        smoke.wait(g.page, lambda: all(abs(a - b) <= 12 for a, b in zip(g.pixel(x, y), BUFF_GOLD)), "the Bag's Buff Tonic icon")
        self.shot(g, "bag-list-390x844")
        g.page.keyboard.press("Escape")
        smoke.wait(g.page, lambda: panel(g)["Panel"] == "", "Bag closed")

        g.tap(*center(g.report()["party"]))
        smoke.wait(g.page, lambda: panel(g)["Panel"] == "party", "Party opened")
        cards = g.report()["roster"]["party"]["cards"]
        members = player["Party"]
        # A Buff Tonic restores the low monster's whole HP; a Tonic heals Sails by exactly 30.
        for slot, item, label in ((LOW_SLOT, BUFF, "Buff Tonic"), (SAILS_SLOT, TONIC, "Tonic")):
            g.tap(*center(cards[slot]))
            ident = members[slot]["ID"]
            v = smoke.wait(g.page, lambda: (u := panel(g))["Panel"] == "monster" and u["Selected"] == ident and u, f"{label}: profile")
            button_color(g, v["Controls"][label], BUTTON, f"{label} offered")
            if item == BUFF:
                self.shot(g, "profile-390x844")
            since, before = len(g.incoming), len(g.outgoing)
            g.tap(*center(v["Controls"][label]))
            res = g.message(lambda m: (m.get("Result") or {}).get("Text") == f"Used a {label}.", label, since=since)
            m, bag = res["Player"]["Party"][slot], res["Player"]["Bag"]
            want = max_hp(m) if item == BUFF else members[slot]["HP"] + 30
            assert m["HP"] == want, (label, m, want)
            assert item == BUFF or want < max_hp(m), f"Sails is still injured, so the Tonic's 30 HP isn't capped: {m}"
            assert bag[item] == (1 if item == BUFF else 2), bag
            sent = [i for i in g.outgoing[before:] if i[0] == ACT_ITEM]
            assert [i[:2] for i in sent] == [[ACT_ITEM, ident << 8 | item]], sent
            # A full-HP monster can't take another.
            if item == BUFF:
                button_color(g, v["Controls"][label], DISABLED, "Buff Tonic off at full HP")
                button_color(g, v["Controls"]["Tonic"], DISABLED, "Tonic off at full HP")
                before = len(g.outgoing)
                g.tap(*center(v["Controls"][label]))
                g.page.wait_for_timeout(300)
                assert not any(i[0] == ACT_ITEM for i in g.outgoing[before:]), "a disabled Buff Tonic was sent"
                self.shot(g, "profile-healed-390x844")
            g.tap(*center(v["Controls"]["back"]))
            smoke.wait(g.page, lambda: panel(g)["Panel"] == "party", f"{label}: back to Party")
        saved = smoke.export_save(self.db, g.player(lambda p: True)["ID"])
        assert saved["Bag"] == [6, 2, 2, 1] and saved["Money"] == 100, (saved["Bag"], saved["Money"])
        assert saved["Party"][LOW_SLOT]["HP"] == max_hp(saved["Party"][LOW_SLOT]) and saved["Party"][SAILS_SLOT]["HP"] == 50
        self.resize(g, (1280, 800))
        g.tap(*center(g.report()["roster"]["party"]["cards"][2]))
        smoke.wait(g.page, lambda: panel(g)["Panel"] == "monster", "desktop profile")
        g.page.wait_for_timeout(300)
        self.shot(g, "profile-1280x800")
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
            run = Run(pw.chromium.launch(), url, db, args.output)
            run.run()
            run.overworld()
        finally:
            smoke.stop(child)
    print("Passed: battle tonic picker with eligible cards only, cancel without spending, and a benched "
          "monster healed, saved and kept on the bench, at 390x844, 844x390 and 1280x800; Buff Tonics "
          "bought, shown in the Bag and used in battle and from a profile for full HP, and a Tonic's 30 HP.")


if __name__ == "__main__":
    main()
