"""Verify the public player guide in desktop and emulated iPhone browsers."""
import argparse
from pathlib import Path
from tempfile import TemporaryDirectory

from playwright.sync_api import expect, sync_playwright

import browser_smoke as smoke


def check(browser, url, label, options):
    with browser.new_context(**options) as context:
        page = context.new_page()
        errors = []
        page.on("pageerror", lambda error: errors.append(str(error)))
        page.goto(url)
        page.get_by_role("link", name="Gameplay Documentation").first.click()
        page.wait_for_url(f"{url}/docs")
        page.get_by_role("heading", level=1, name="How to play Lowtide").wait_for()
        links = page.get_by_role("navigation", name="On this page").get_by_role("link")
        assert links.count() >= 12
        assert links.evaluate_all("""links => links.every(a => a.hash && document.querySelectorAll(a.hash).length === 1)""")
        for bookmark in ("how-to-play", "monsters-and-battles", "the-coast", "other-riders"):
            assert page.locator(f"#{bookmark}").count() == 1, bookmark
        page.screenshot(path=f"build/guide-{label}-contents.png")
        travel = page.get_by_role("link", name="Fast travel with a Flying monster")
        travel.click()
        page.wait_for_url(f"{url}/docs#fast-travel-with-a-flying-monster")
        expect(page.get_by_role("heading", name="Fast travel with a Flying monster")).to_be_in_viewport()

        assert page.evaluate("document.documentElement.scrollWidth === document.documentElement.clientWidth"), label
        assert page.locator('img[src^="/assets/beast-"]').count() == 92
        emblems = page.locator('img.emblem[src^="/assets/emblem-"]')
        assert emblems.count() > 100, label
        assert emblems.evaluate_all("""images => Promise.all(images.map(i => i.decode()))
            .then(() => images.every(i => i.naturalWidth === 22 && i.naturalHeight === 22))"""), label
        pictures = page.locator(".guide-image img")
        assert pictures.count() >= 10, label
        for illustration in ("shop", "nickname"):
            src = f"/guide-images/guide-{illustration}.png"
            expect(page.locator(f'a.guide-image[href="{src}"] > img[src="{src}"]')).to_have_count(1)
        for picture in pictures.all():
            picture.scroll_into_view_if_needed()
            picture.evaluate("(image) => image.decode()")
            assert picture.evaluate("""image => {
                const r = image.getBoundingClientRect();
                return image.loading === 'lazy' && image.decoding === 'async' &&
                    image.naturalWidth === Number(image.getAttribute('width')) &&
                    image.naturalHeight === Number(image.getAttribute('height')) &&
                    r.width > 0 && r.height > 0 && r.left >= 0 && r.right <= innerWidth &&
                    r.height <= innerHeight * 0.7 + 1 &&
                    Math.abs(r.width - r.height * image.naturalWidth / image.naturalHeight) < 1;
            }"""), (label, picture.get_attribute("src"))
        online = page.get_by_role("link", name="The Online tab with a Fast Travel to Player button beside an active rider")
        online.scroll_into_view_if_needed()
        page.screenshot(path=f"build/guide-{label}-illustration.png")
        src = online.get_attribute("href")
        online.click()
        page.wait_for_url(url + src)
        assert page.locator("img").evaluate("(image) => image.complete && image.naturalWidth > 0")
        missing = context.request.get(f"{url}/guide-images/guide-unreferenced.png")
        assert missing.status == 404
        page.go_back()
        page.get_by_role("link", name="Play Lowtide").click()
        page.wait_for_url(url + "/")
        page.get_by_role("link", name="Sign in with Discord").wait_for()
        assets = page.evaluate("""performance.getEntriesByType('resource')
            .filter(entry => new URL(entry.name).pathname.startsWith('/guide-images/'))
            .map(entry => entry.name)""")
        assert not assets and not errors, (assets, errors)


def run(pw, engine, url):
    with getattr(pw, engine).launch() as browser:
        phone = dict(pw.devices["iPhone 13"])
        phone.pop("default_browser_type")
        portrait = phone["viewport"]
        landscape = {"width": portrait["height"], "height": portrait["width"]}
        check(browser, url, f"{engine}-desktop", {"viewport": {"width": 1280, "height": 800}})
        check(browser, url, f"{engine}-portrait", phone)
        check(browser, url, f"{engine}-landscape", phone | {"viewport": landscape, "screen": landscape})


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--engine", choices=("chromium", "webkit"), default="chromium")
    parser.add_argument("--url", help="use an already running local test server")
    args = parser.parse_args()
    Path("build").mkdir(exist_ok=True)
    with sync_playwright() as pw:
        if args.url:
            run(pw, args.engine, args.url.rstrip("/"))
        else:
            smoke.DISCORD = smoke.FakeDiscord()
            with TemporaryDirectory(dir="build") as tmp:
                child, url = smoke.start(Path(tmp) / "game.db", smoke.free_addr())
                try:
                    run(pw, args.engine, url)
                finally:
                    smoke.stop(child)
    print(f"Passed: {args.engine} guide links, public assets, and desktop/iPhone portrait and landscape.")


if __name__ == "__main__":
    main()
