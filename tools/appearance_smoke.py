"""Verify appearance selection and native mobile/desktop trainer nickname editing."""
import re
from pathlib import Path
from tempfile import TemporaryDirectory

from PIL import ImageChops
from playwright.sync_api import expect, sync_playwright

import browser_smoke as smoke


def nicknames(browser, url):
    mobile = smoke.Game(browser)
    mobile.launch(url)
    p = mobile.player(lambda p: p["Name"] == mobile.user["global_name"])
    mobile.tap(64, mobile.h - 26)
    edit = mobile.page.get_by_role("button", name="Edit nickname")
    edit.tap()
    field = mobile.page.get_by_role("textbox", name="Trainer nickname")
    expect(field).to_be_focused()
    expect(field).to_have_value(p["Name"])
    mobile.shot("nickname-editor-portrait")
    mark = len(mobile.outgoing)
    field.fill(" bad")
    mobile.page.get_by_role("button", name="Save nickname").tap()
    expect(mobile.page.get_by_role("status").last).to_have_text("Enter a name with single spaces between words.")
    assert len(mobile.outgoing) == mark
    edit.tap()
    field.press("ControlOrMeta+a")
    mobile.page.keyboard.insert_text("Zoë Tide")
    field.press("Enter")
    mobile.message(lambda m: (m.get("Name") or {}).get("Name") == "Zoë Tide", "mobile nickname saved")
    expect(edit).to_be_visible()
    mobile.shot("nickname-portrait")
    mobile.tap(203, 43)
    assert mobile.starter(0)["Name"] == "Zoë Tide"

    desktop = smoke.Game(browser, mobile=False)
    desktop.launch(url)
    d = desktop.player(lambda p: p["Name"] == desktop.user["global_name"])
    desktop.tap(64, desktop.h - 28)
    desktop_edit = desktop.page.get_by_role("button", name="Edit nickname")
    expect(desktop_edit).to_be_visible()
    desktop.shot("nickname-landscape")
    desktop_edit.focus()
    desktop_edit.press("Enter")
    field = desktop.page.get_by_role("textbox", name="Trainer nickname")
    expect(field).to_be_focused()
    desktop.shot("nickname-editor-landscape")
    field.fill("Cancelled")
    field.press("Escape")
    expect(field).not_to_be_visible()
    desktop_edit.click()
    expect(field).to_have_value(d["Name"])

    mobile.can_interact()
    mobile.tap(132, 12)
    mobile.message(lambda m: m.get("Riders"), "online list")
    mobile.tap(116, 75)
    rows = mobile.message(lambda m: m.get("Directory"), "directory")["Directory"]["Riders"]
    row = next(i for i, rider in enumerate(rows) if rider["ID"] == d["ID"])
    mobile.tap(120, 110 + 39 * row)
    mobile.message(lambda m: (m.get("Profile") or {}).get("ID") == d["ID"], "observer's open profile")
    name_clip = (*mobile.xy(57, 64), *mobile.xy(220, 80))
    mobile.page.wait_for_function("() => new Promise(resolve => requestAnimationFrame(() => resolve(true)))")
    before = mobile.shot().crop(name_clip)
    mark = len(mobile.incoming)
    field.fill("Captain Reef")
    desktop.page.get_by_role("button", name="Save nickname").click()
    mobile.message(lambda m: (m.get("Name") or {}).get("Name") == "Captain Reef", "live observer delta", since=mark)
    smoke.wait(mobile.page, lambda: ImageChops.difference(before, mobile.shot().crop(name_clip)).getbbox(),
               "open profile title repainted")
    assert not any(m.get("Profile") for m in mobile.incoming[mark:]), "profile wasn't fetched again"

    mark = len(desktop.incoming)
    desktop.page.reload()
    assert desktop.player(lambda p: p["Name"] == "Captain Reef", since=mark)["ID"] == d["ID"]
    desktop.tap(64, desktop.h - 28)
    desktop.page.get_by_role("button", name="Reset to Discord display name").click()
    desktop.message(lambda m: (m.get("Name") or {}).get("Name") == d["Name"], "reset to verified Discord name")
    assert not (mobile.errors or desktop.errors), (mobile.errors, desktop.errors)


def main():
    smoke.DISCORD = smoke.FakeDiscord()
    with TemporaryDirectory() as tmp, sync_playwright() as pw:
        child, url = smoke.start(Path(tmp) / "game.db", smoke.free_addr())
        try:
            browser = pw.chromium.launch()
            g = smoke.Game(browser)
            looks = []
            g.page.on("request", lambda r: looks.append(r.url) if re.search(r"/assets/[0-9a-f]+/look-", r.url) else None)
            g.launch(url)
            g.color(23, g.h - 30, smoke.BUTTON, "onboarding appearance button")
            assert not looks
            g.tap(64, g.h - 26)
            y = 30 + (g.h - 150) // 2
            for _ in range(6):
                g.tap(36, y + 52)
            smoke.wait(g.page, lambda: looks, "one of the new LPC appearances loads")
            g.color(74, y + 114, smoke.GOLD, "preview ready")
            g.shot("appearance-mobile")
            first = len(g.incoming)
            g.tap(120, y + 116)
            selected = g.player(lambda p: p.get("Appearance", 0) >= 21, since=first)
            assert not selected["Party"]
            g.tap(204, 43)
            g.starter(0)
            g.page.reload()
            restored = g.player(lambda p: p.get("Party") and p["Appearance"] == selected["Appearance"])
            assert restored["ID"] == selected["ID"]
            assert not g.errors, g.errors
            g.page.close()
            nicknames(browser, url)
        finally:
            smoke.stop(child)
    print("Passed: lazy appearance preview, selection, native nickname input, live profile update, restore and reset.")


if __name__ == "__main__":
    main()
