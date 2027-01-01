"""Check the Tonic, the Buff Tonic and the Cordial in the real client.

Runs the real server on a temporary database and drives the compiled WASM client in Chromium.
In a wild battle, Bag → Tonic opens a picker of the six party monsters with only the injured,
conscious ones enabled, at 390x844, 844x390 and 1280x800. Back, Escape and taps on disabled
cards send nothing and leave the tonics and the turn alone. Choosing the benched, injured
Sails heals it by 30 without sending it in, uses one tonic and the turn, and is saved; Bag →
Buff Tonic then restores another benched monster's whole HP. Outside battle, a rider buys Buff
Tonics at the shop for $500 each, sees them in the Bag, and uses one from a monster's profile
for full HP; a Tonic there still heals exactly 30. In battle, Bag → Cordial offers only the
fainted, benched Vesper and revives it to half its max HP without sending it in.

From the overworld Bag, a rider buys Cordials for $1,000 (and can't with $500), then each
usable item's Use opens the same picker with only the monsters it can help enabled: Back,
Escape and disabled cards spend nothing, and a Cordial revives the fainted Vesper to half HP,
a Tonic heals 30 and a Buff Tonic fully heals, each used once and saved, at 390x844 by touch
and at 1280x800 by keyboard and mouse; the Bag and picker also render at 844x390.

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
ACT_ITEM, ACT_BUY, TONIC, BUFF, CORDIAL, SAILS_SLOT, VESPER_SLOT, LOW_SLOT = 6, 8, 2, 3, 4, 1, 3, 4
BUFF_GOLD = (242, 193, 61)


def max_hp(m):
    return BASE_HP[m["Species"]] + 4 * m["Level"]


def eligible(m, item=TONIC):
    """The server's rule: a tonic needs an injured, conscious monster and a Cordial a fainted one."""
    if item == CORDIAL:
        return m["HP"] == 0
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
    def cell_color(g, r, color, name):
        """Check a Bag cell's colour at its bottom-right corner, clear of a stacked label."""
        g.color(*Run.far(r), color, name)

    @staticmethod
    def far(r):
        return r["Max"]["X"] - 4, r["Max"]["Y"] - 4

    @staticmethod
    def corner(r):
        return r["Min"]["X"] + 4, r["Min"]["Y"] + 4

    def picker(self, g, members, name, item=TONIC):
        """Tap the item, then check every card: only the monsters it can help can be chosen."""
        g.tap(*center(self.layout(g)["bagCells"][item]))
        self.cards(g, members, name, item)

    def cards(self, g, members, name, item):
        cards = self.layout(g)["tonic"]["cards"]
        first = next(i for i, m in enumerate(members) if eligible(m, item))
        g.read_until(lambda: g.pixel(*self.corner(cards[first])) == BUTTON, f"{name}: picker")
        for i, m in enumerate(members):
            button_color(g, cards[i], BUTTON if eligible(m, item) else DISABLED, f"{name}: card {i + 1}")

    def unchanged(self, g, before, tonics, turn, name):
        assert not any(i[0] == ACT_ITEM for i in g.outgoing[before:]), f"{name}: sent {g.outgoing[before:]}"
        p = smoke.export_save(self.db, self.id)
        assert p["Bag"][TONIC] == tonics and p["Turn"] == turn, f"{name}: {p['Bag']} turn {p['Turn']}"

    def run(self):
        state = save("Marisol", 32, (1, 17, 10, 3))
        state["Party"] = party()
        state["Bag"] = [6, 2, 3, 1, 1]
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
            self.cell_color(g, self.layout(g)["bagCells"][BUFF], GOLD, f"{name}: Bag's Buff Tonic")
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
        g.read_until(lambda: g.pixel(*self.far(self.layout(g)["bagCells"][BUFF])) == GOLD, "Bag's Buff Tonic")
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
        self.cell_color(g, self.layout(g)["bagCells"][BUFF], DISABLED, "no Buff Tonics left")

        # A Cordial's picker offers only the fainted Vesper and revives it on the bench.
        self.picker(g, p["Party"], "Cordial", CORDIAL)
        self.shot(g, "cordial-picker-390x844")
        since, before, turn = len(g.incoming), len(g.outgoing), p["Turn"]
        g.tap(*center(self.layout(g)["tonic"]["cards"][VESPER_SLOT]))
        smoke.wait(g.page, lambda: any(i[0] == ACT_ITEM for i in g.outgoing[before:]), "Cordial sent")
        sent = next(i for i in g.outgoing[before:] if i[0] == ACT_ITEM)
        assert sent[1] == members[VESPER_SLOT]["ID"] << 8 | CORDIAL, sent
        p = g.player(lambda p: p["Turn"] == turn + 1, since=since)
        vesper = p["Party"][VESPER_SLOT]
        assert vesper["HP"] == max_hp(vesper) // 2, vesper
        assert p["Bag"][CORDIAL] == 0 and p["Battle"]["Active"] == 0, (p["Bag"], p["Battle"])
        texts = g.read_on("Cordial messages")
        assert "Used a Cordial on Vesper." in texts, texts
        saved = smoke.export_save(self.db, self.id)
        assert saved["Party"][VESPER_SLOT]["HP"] == vesper["HP"] and saved["Bag"][CORDIAL] == 0, saved["Bag"]
        g.read_until(lambda: g.pixel(*self.corner(self.layout(g)["bagCells"][TONIC])) == GOLD, "Bag after the Cordial")
        self.cell_color(g, self.layout(g)["bagCells"][CORDIAL], DISABLED, "no Cordials left")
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
        assert player["Bag"] == [6, 2, 3, 0, 0], f"a save without Buff Tonics or Cordials loads with none: {player['Bag']}"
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
        assert saved["Bag"] == [6, 2, 2, 1, 0] and saved["Money"] == 100, (saved["Bag"], saved["Money"])
        assert saved["Party"][LOW_SLOT]["HP"] == max_hp(saved["Party"][LOW_SLOT]) and saved["Party"][SAILS_SLOT]["HP"] == 50
        self.resize(g, (1280, 800))
        g.tap(*center(g.report()["roster"]["party"]["cards"][2]))
        smoke.wait(g.page, lambda: panel(g)["Panel"] == "monster", "desktop profile")
        g.page.wait_for_timeout(300)
        self.shot(g, "profile-1280x800")
        assert not g.errors, g.errors
        g.page.context.close()

    def use(self, g, item, members, name):
        """From the open Bag, choose item's Use and check the picker offers only the monsters it helps."""
        g.tap(*center(g.report()["bagUse"][item]))
        smoke.wait(g.page, lambda: panel(g)["Panel"] == "use", f"{name}: picker opened")
        self.cards(g, members, name, item)

    def nothing_sent(self, g, before, bag, name):
        g.page.wait_for_timeout(300)
        assert not any(i[0] == ACT_ITEM for i in g.outgoing[before:]), f"{name}: sent {g.outgoing[before:]}"
        assert smoke.export_save(self.db, g.player(lambda p: True)["ID"])["Bag"] == bag, f"{name}: Bag changed"

    def used(self, g, item, slot, members, name):
        """Choose the card in slot; the item is used once and the Bag returns with the news."""
        since, before = len(g.incoming), len(g.outgoing)
        g.tap(*center(g.report()["tonic"]["cards"][slot]))
        label = ("Tonic", "Buff Tonic", "Cordial")[item - TONIC]
        res = g.message(lambda m: (m.get("Result") or {}).get("Text") == f"Used a {label}.", name, since=since)
        sent = [i[:2] for i in g.outgoing[before:] if i[0] == ACT_ITEM]
        assert sent == [[ACT_ITEM, members[slot]["ID"] << 8 | item]], sent
        smoke.wait(g.page, lambda: (u := panel(g))["Panel"] == "bag" and u.get("Notice") == f"Used a {label}.", f"{name}: back in the Bag")
        return res["Player"]

    def bag_use(self):
        """Buy Cordials, then use a Cordial, a Tonic and a Buff Tonic from the overworld Bag by touch."""
        state = save("Marisol", 32, (29, 4, 3, 3), Money=2500, Bag=[6, 2, 3, 1])
        state["Party"] = party()
        state["Party"][SAILS_SLOT]["HP"] = 20
        g = smoke.Game(self.browser)
        seed(g, self.url, self.db, state)
        g.launch(self.url, signed_in=True)
        player = g.player(lambda p: True)
        members = player["Party"]
        assert player["Bag"] == [6, 2, 3, 1, 0], f"a save without Cordials loads with none: {player['Bag']}"
        g.can_interact()
        g.interact()
        g.message(lambda m: (m.get("Result") or {}).get("Panel") == "shop", "shop opened")
        buy = g.report()["shopBuy"][CORDIAL]
        for money, owned in ((1500, 1), (500, 2)):
            button_color(g, buy, GOLD, f"Cordial affordable with ${money + 1000}")
            since, before = len(g.incoming), len(g.outgoing)
            g.tap(*center(buy))
            res = g.message(lambda m: (m.get("Result") or {}).get("Text") == "Bought Cordial.", "bought a Cordial", since=since)
            assert res["Player"]["Money"] == money and res["Player"]["Bag"][CORDIAL] == owned, res["Player"]
            assert [i[:2] for i in g.outgoing[before:] if i[0] == ACT_BUY] == [[ACT_BUY, CORDIAL]], g.outgoing[before:]
        button_color(g, buy, DISABLED, "$500 can't buy a Cordial")
        before = len(g.outgoing)
        g.tap(*center(buy))
        g.page.wait_for_timeout(300)
        assert not any(i[0] == ACT_BUY for i in g.outgoing[before:]), "a disabled Buy sent a purchase"
        saved = smoke.export_save(self.db, player["ID"])
        assert saved["Money"] == 500 and saved["Bag"][CORDIAL] == 2, (saved["Money"], saved["Bag"])
        self.shot(g, "cordial-shop-390x844")
        g.page.keyboard.press("Escape")
        smoke.wait(g.page, lambda: panel(g)["Panel"] == "", "shop closed")

        bag = [6, 2, 3, 1, 2]
        g.tap(*center(g.report()["bag"]))
        smoke.wait(g.page, lambda: panel(g)["Panel"] == "bag", "Bag opened")
        uses = g.report()["bagUse"]
        for j in (0, 1):
            assert uses[j]["Max"]["X"] <= uses[j]["Min"]["X"], f"item {j} has no Use: {uses[j]}"
        for j in (TONIC, BUFF, CORDIAL):
            button_color(g, uses[j], GOLD, f"item {j}'s Use")
        self.shot(g, "bag-use-390x844")

        # Cancelling with Back, Escape or a disabled card spends nothing, in portrait and landscape.
        for size, cancel in (((390, 844), "back"), ((844, 390), "Escape")):
            name = key(size)
            self.resize(g, size)
            before = len(g.outgoing)
            self.use(g, CORDIAL, members, f"{name} Cordial")
            self.shot(g, f"use-cordial-{name}")
            for slot in (0, SAILS_SLOT):
                g.tap(*center(g.report()["tonic"]["cards"][slot]))
            if cancel == "back":
                g.tap(*center(g.report()["tonic"]["back"]))
            else:
                g.page.keyboard.press("Escape")
            smoke.wait(g.page, lambda: panel(g)["Panel"] == "bag", f"{name}: {cancel} returns to the Bag")
            self.nothing_sent(g, before, bag, f"{name} cancelled picker")
            if size[0] > size[1]:
                g.page.wait_for_timeout(300)
                self.shot(g, f"bag-use-{name}")
        self.resize(g, (390, 844))

        self.use(g, CORDIAL, members, "Cordial")
        p = self.used(g, CORDIAL, VESPER_SLOT, members, "Cordial")
        vesper = p["Party"][VESPER_SLOT]
        assert vesper["HP"] == max_hp(vesper) // 2 and p["Bag"][CORDIAL] == 1, (vesper, p["Bag"])
        self.shot(g, "bag-after-cordial-390x844")
        self.use(g, TONIC, p["Party"], "Tonic")
        p = self.used(g, TONIC, SAILS_SLOT, p["Party"], "Tonic")
        assert p["Party"][SAILS_SLOT]["HP"] == 50 and p["Bag"][TONIC] == 2, p["Bag"]
        self.use(g, BUFF, p["Party"], "Buff Tonic")
        self.shot(g, "use-buff-390x844")
        p = self.used(g, BUFF, LOW_SLOT, p["Party"], "Buff Tonic")
        low = p["Party"][LOW_SLOT]
        assert low["HP"] == max_hp(low) and p["Bag"][BUFF] == 0, (low, p["Bag"])
        button_color(g, g.report()["bagUse"][BUFF], DISABLED, "no Buff Tonics left to use")
        saved = smoke.export_save(self.db, player["ID"])
        assert saved["Bag"] == [6, 2, 2, 0, 1], saved["Bag"]
        assert [m["HP"] for m in saved["Party"]] == [m["HP"] for m in p["Party"]], saved["Party"]
        assert not g.errors, g.errors
        g.page.context.close()

    def bag_keyboard(self):
        """At 1280x800, reach a Cordial's Use and the fainted monster's card with the keyboard,
        then cancel a Tonic with Escape and use one with the mouse."""
        state = save("Marisol", 32, (29, 4, 3, 3), Bag=[0, 0, 1, 1, 1])
        state["Party"] = party()
        g = smoke.Game(self.browser, mobile=False)
        seed(g, self.url, self.db, state)
        g.launch(self.url, signed_in=True)
        members = g.player(lambda p: True)["Party"]
        smoke.wait(g.page, lambda: g.page.keyboard.press("b") or panel(g)["Panel"] == "bag", "Bag opened with B")
        g.page.wait_for_timeout(300)
        self.shot(g, "bag-use-1280x800")

        def focus(target, name):
            for _ in range(40):
                if panel(g).get("Focus") == target:
                    return
                g.page.keyboard.press("ArrowDown")
                g.page.wait_for_timeout(60)
            raise AssertionError(f"the keyboard never reached {name}")
        focus(g.report()["bagUse"][CORDIAL], "the Cordial's Use")
        g.page.keyboard.press("Enter")
        smoke.wait(g.page, lambda: panel(g)["Panel"] == "use", "picker opened with Enter")
        self.cards(g, members, "keyboard Cordial", CORDIAL)
        self.shot(g, "use-cordial-1280x800")
        focus(g.report()["tonic"]["cards"][VESPER_SLOT], "Vesper's card")
        since, before = len(g.incoming), len(g.outgoing)
        g.page.keyboard.press("Enter")
        res = g.message(lambda m: (m.get("Result") or {}).get("Text") == "Used a Cordial.", "keyboard Cordial", since=since)
        assert [i[:2] for i in g.outgoing[before:] if i[0] == ACT_ITEM] == [[ACT_ITEM, members[VESPER_SLOT]["ID"] << 8 | CORDIAL]]
        vesper = res["Player"]["Party"][VESPER_SLOT]
        assert vesper["HP"] == max_hp(vesper) // 2 and res["Player"]["Bag"] == [0, 0, 1, 1, 0], res["Player"]["Bag"]
        smoke.wait(g.page, lambda: panel(g)["Panel"] == "bag", "back in the Bag")

        before = len(g.outgoing)
        self.use(g, TONIC, res["Player"]["Party"], "mouse Tonic")
        g.page.keyboard.press("Escape")
        smoke.wait(g.page, lambda: panel(g)["Panel"] == "bag", "Escape returns to the Bag")
        self.nothing_sent(g, before, [0, 0, 1, 1, 0], "Escape")
        self.use(g, TONIC, res["Player"]["Party"], "mouse Tonic")
        p = self.used(g, TONIC, SAILS_SLOT, res["Player"]["Party"], "mouse Tonic")
        assert p["Party"][SAILS_SLOT]["HP"] == members[SAILS_SLOT]["HP"] + 30 and p["Bag"][TONIC] == 0, p["Bag"]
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
            run.bag_use()
            run.bag_keyboard()
        finally:
            smoke.stop(child)
    print("Passed: battle tonic picker with eligible cards only, cancel without spending, and a benched "
          "monster healed, saved and kept on the bench, at 390x844, 844x390 and 1280x800; Buff Tonics "
          "bought, shown in the Bag and used in battle and from a profile for full HP, and a Tonic's 30 HP; "
          "a battle Cordial reviving the bench to half HP; Cordials bought, and a Tonic, Buff Tonic and "
          "Cordial used from the overworld Bag's picker by touch, keyboard and mouse, with cancels spending nothing.")


if __name__ == "__main__":
    main()
