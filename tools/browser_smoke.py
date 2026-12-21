"""Play two real WASM clients against a temporary world, then restart it."""
import re
import subprocess
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import expect, sync_playwright


def start(db, addr):
    child = subprocess.Popen(
        ["./build/lowtide", "-addr", addr, "-db", str(db)],
        stdout=subprocess.DEVNULL,
        stderr=subprocess.PIPE,
        text=True,
    )
    line = child.stderr.readline()
    if "is ready at " not in line:
        child.terminate()
        child.wait(timeout=10)
        raise RuntimeError(line or "Lowtide did not start")
    return child, line.split("is ready at ")[1].strip()


def stop(child):
    child.terminate()
    child.wait(timeout=10)
    if child.returncode:
        raise RuntimeError(child.stderr.read())
    child.stderr.close()


def tap_steps(page, direction, steps):
    for _ in range(steps):
        page.locator(f'[data-dir="{direction}"]').tap()
        page.wait_for_timeout(205)


def button(page, name):
    return page.get_by_role("button", name=name, exact=True)


def screenshot(page, name):
    page.screenshot(path=f"build/{name}.png")


def play(browser, url, errors):
    desktop = browser.new_page(viewport={"width": 1280, "height": 800})
    mobile = browser.new_page(viewport={"width": 390, "height": 844}, is_mobile=True, has_touch=True)
    mobile_frames = []
    mobile.on("websocket", lambda socket: socket.on("framereceived", lambda raw: mobile_frames.append(len(raw))))
    for page in [desktop, mobile]:
        page.on("pageerror", lambda exc: errors.append(str(exc)))
        page.goto(url)
    expect(button(desktop, "Skim Water")).to_be_visible(timeout=20_000)
    expect(button(mobile, "Smog Fire")).to_be_visible(timeout=20_000)
    screenshot(mobile, "starter-mobile")
    button(desktop, "Skim Water").click()
    button(mobile, "Smog Fire").tap()
    expect(mobile.locator("#location")).to_contain_text("Del Mar")
    expect(desktop.locator("#location")).to_contain_text("Del Mar")
    desktop.keyboard.press("ArrowRight", delay=80)
    desktop.wait_for_timeout(250)
    screenshot(desktop, "town-desktop")
    screenshot(mobile, "town-mobile")
    assert mobile.locator("#identity").inner_text() != desktop.locator("#identity").inner_text()

    button(mobile, "Guide").tap()
    button(mobile, "Challenge").tap()
    expect(button(desktop, "Accept duel")).to_be_visible()
    button(desktop, "Accept duel").click()
    expect(mobile.locator("#panel")).to_contain_text("Friendly match")
    mobile.locator('[data-op="4"][data-arg="0"]').tap()
    expect(mobile.locator("#panel")).to_contain_text("Waiting for the other trainer")
    desktop.locator('[data-op="4"][data-arg="0"]').click()
    expect(mobile.locator(".log")).to_contain_text("used Bump")
    button(desktop, "Forfeit").click()
    expect(mobile.locator("#notice")).to_contain_text("You won the friendly duel")
    button(mobile, "Party").tap()
    expect(mobile.locator("#panel")).to_contain_text("Smog")
    expect(mobile.locator("#panel")).to_contain_text("48/48 HP")
    button(mobile, "Close").tap()

    first = len(mobile_frames)
    tap_steps(mobile, 2, 8)
    last = len(mobile_frames)
    print(f"Eight movement steps: {sum(mobile_frames[first:last])} downstream WebSocket payload bytes in {last-first} frames")
    tap_steps(mobile, 3, 1)
    button(mobile, "Talk").tap()
    expect(mobile.locator("#panel")).to_contain_text("Supply shop")
    button(mobile, "Buy $70").tap()
    expect(mobile.locator("#panel")).to_contain_text("$70")
    button(mobile, "Close").tap()
    tap_steps(mobile, 2, 17)
    expect(mobile.locator("#location")).to_contain_text("Sunline")
    expect(desktop.locator("#location")).to_contain_text("Del Mar")
    tap_steps(mobile, 2, 5)
    tap_steps(mobile, 3, 1)
    for i in range(60):
        if button(mobile, "Run").is_visible():
            break
        tap_steps(mobile, 2 if i % 2 == 0 else 1, 1)
    expect(button(mobile, "Run")).to_be_visible()
    expect(mobile.locator(".foe")).to_be_visible()
    mobile.wait_for_timeout(350)
    screenshot(mobile, "battle-mobile")
    mobile.locator('[data-op="4"][data-arg="0"]').tap()
    expect(mobile.locator(".log")).to_contain_text("used Bump")
    # A reload opens a new socket and restores the private in-progress battle.
    mobile.reload()
    expect(button(mobile, "Run")).to_be_visible(timeout=20_000)
    return mobile, desktop


def main():
    Path("build").mkdir(exist_ok=True)
    errors = []
    with TemporaryDirectory() as tmp, sync_playwright() as pw:
        db = Path(tmp) / "game.db"
        child, url = start(db, "127.0.0.1:0")
        try:
            browser = pw.chromium.launch()
            mobile, desktop = play(browser, url, errors)
        finally:
            stop(child)
        child, _ = start(db, url.removeprefix("http://"))
        try:
            expect(button(mobile, "Run")).to_be_visible(timeout=20_000)
            expect(mobile.locator("#connection")).to_have_text("Online", timeout=20_000)
            button(mobile, "Run").tap()
            expect(mobile.locator("#location")).to_contain_text("Sunline")
            button(mobile, "Bag").tap()
            expect(mobile.locator("#panel")).to_contain_text("Grip Snare ×1")
            expect(mobile.locator("#panel")).to_contain_text("$70")
            expect(desktop.locator("#connection")).to_have_text("Online", timeout=20_000)
            button(desktop, "Party").click()
            expect(desktop.locator("#panel")).to_contain_text("Skim")
            expect(desktop.locator("#panel")).not_to_contain_text(re.compile("Smog|Burr"))
            assert not errors, errors
            print("Passed: mobile and desktop WASM, multiplayer, consent duel, shop, wild combat, reload and restart.")
        finally:
            stop(child)


if __name__ == "__main__":
    main()
