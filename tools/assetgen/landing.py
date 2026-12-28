"""Draw the sign-in page's coastal sunset scenery, feature icons and social preview image.

    landing.py ASSETS SCREENSHOTS OUT

ASSETS is the generated game asset directory, whose Snare icon and monster sprites the page
reuses. SCREENSHOTS holds the page's gameplay screenshots, which the preview image shows.
Everything else here is original art drawn from code. The sky between these sprites is the page's CSS
gradient, so the sprites stay small and their transparent pixels let it show through.
"""
import random
import sys
from pathlib import Path

from PIL import Image, ImageDraw, ImageFont

import lpc

FONT = Path(__file__).resolve().parents[2] / "internal/client/fonts/Silkscreen-Regular.ttf"

INK = "#263345"
# The ocean's bands from the horizon down; the coast and its repeating edge share them.
SEA = ["#4f6f82", "#3e6276", "#33586c", "#2b4d61", "#254457", "#203c4e", "#1c3545", "#19303f"]
HORIZON = 40
HEIGHT = 96


def art(w, h):
    im = Image.new("RGBA", (w, h))
    return im, ImageDraw.Draw(im)


def save(im, path):
    """Save an exact palette PNG; every sprite here has far fewer than 256 colours."""
    clear = [(0, 0, 0, 0) if p[3] == 0 else p for p in lpc.pixels(im)]
    palette = sorted(set(clear))
    assert len(palette) <= 256, path
    index = {c: i for i, c in enumerate(palette)}
    out = Image.new("P", im.size)
    out.putpalette([v for c in palette for v in c[:3]])
    out.putdata([index[p] for p in clear])
    out.save(path, optimize=True, transparency=bytes(c[3] for c in palette))


def sea_rows(d, w):
    """Ocean bands that get taller toward the viewer, so the water reads as receding."""
    y = HORIZON
    for i, color in enumerate(SEA):
        h = 2 + round(i * 1.4)
        if y >= HEIGHT:
            break
        d.rectangle((0, y, w - 1, min(HEIGHT, y + h) - 1), color)
        y += h
    if y < HEIGHT:
        d.rectangle((0, y, w - 1, HEIGHT - 1), SEA[-1])


def ripples(d, rnd, x0, x1, count):
    """Short light wave crests on the band just above them, longer nearer the viewer."""
    for _ in range(count):
        y = rnd.randrange(HORIZON + 3, HEIGHT - 2)
        depth = (y - HORIZON) / (HEIGHT - HORIZON)
        n = 2 + int(depth * 6) + rnd.randrange(3)
        x = rnd.randrange(x0, x1 - n)
        d.line((x, y, x + n, y), "#4d7488" if depth < .5 else "#36607a")


def sea():
    """The ocean's repeating edge, laid behind the coast so wide screens never run out of sea."""
    im, d = art(64, HEIGHT)
    sea_rows(d, 64)
    ripples(d, random.Random(3), 1, 63, 14)
    return im


def coast():
    w = 480
    im, d = art(w, HEIGHT)
    rnd = random.Random(7)
    sun = 168
    # A dithered glow, then the sun itself, half set.
    for y in range(HORIZON - 34, HORIZON):
        for x in range(sun - 60, sun + 61):
            r = ((x - sun) ** 2 + ((y - HORIZON) * 1.7) ** 2) ** .5
            if r < 30 and (x + y) % 2 == 0:
                d.point((x, y), (201, 131, 122, 80))
            elif r < 48 and x % 2 == 0 and y % 2 == 0:
                d.point((x, y), (201, 131, 122, 48))
    for r, color in ((15, "#d98e78"), (13, "#f5bc79"), (9, "#ffd9a0"), (4, "#fff1c8")):
        d.ellipse((sun - r, HORIZON - r - 1, sun + r, HORIZON + r - 1), color)
    # Distant islands, low and blue-violet against the glow.
    for x, top, width, color in ((26, 31, 70, "#3a4a66"), (78, 35, 38, "#44536f"),
                                 (300, 33, 54, "#3a4a66"), (350, 36, 32, "#44536f"), (420, 34, 40, "#3d4d69")):
        for i in range(width):
            t = abs(i - width / 2) / (width / 2)
            h = round((HORIZON - top) * (1 - t ** 2.2))
            if h > 0:
                d.line((x + i, HORIZON - h, x + i, HORIZON - 1), color)
    # A lone palm on the near island.
    d.line((318, 24, 319, 31), "#2d3a52")
    d.line((317, 24, 315, 26), "#2d3a52")
    d.line((319, 24, 322, 25), "#2d3a52")
    d.line((316, 23, 321, 23), "#2d3a52")
    sea_rows(d, w)
    # Peach cloud strata near the horizon, lit from below.
    for x, y, n in ((52, 22, 66), (92, 28, 40), (196, 17, 74), (232, 25, 46), (128, 11, 30),
                    (372, 19, 56), (398, 26, 32), (8, 30, 30)):
        d.rectangle((x, y + 1, x + n, y + 2), "#c98478")
        d.line((x + 2, y + 3, x + n - 3, y + 3), "#8f6a7c")
        d.rectangle((x + n // 5, y - 1, x + n * 3 // 5, y), "#e8a588")
        d.line((x + n // 5 + 3, y - 2, x + n * 2 // 5, y - 2), "#e8a588")
        d.line((x + n // 5 + 2, y - 1, x + n // 3, y - 1), "#f3c39a")
        d.line((x + 1, y + 1, x + n // 4, y + 1), "#f3c39a")
    # The sun's reflection, a column of broken light that widens toward the viewer.
    for y in range(HORIZON + 1, HEIGHT - 1, 2):
        depth = (y - HORIZON) / (HEIGHT - HORIZON)
        spread = 6 + depth * 34
        for _ in range(2 + int(depth * 3)):
            n = rnd.randrange(2, 5 + int(depth * 8))
            x = round(sun + rnd.uniform(-spread, spread) - n / 2)
            d.line((x, y, x + n, y), "#f5bc79" if rnd.random() < .55 - depth * .3 else "#c9837a")
    ripples(d, rnd, 0, w, 90)
    return im


def lighthouse():
    """A grassy, rocky headland with a lit lighthouse, anchored to the page's lower right."""
    w, h = 168, 112
    im, d = art(w, h)
    # Rock: a cliff face that steps down into the sea toward the left.
    cliff = [(w, 52), (120, 50), (96, 56), (78, 64), (60, 76), (44, 88), (30, 98), (18, h), (w, h)]
    d.polygon(cliff, "#2f3d45")
    # Weathered boulders, lit from the sunset on their upper left, clipped to the cliff.
    rock, r = art(w, h)
    rnd = random.Random(11)
    for _ in range(60):
        x, y = rnd.randrange(10, w), rnd.randrange(50, h)
        bw, bh = rnd.randrange(8, 20), rnd.randrange(5, 10)
        r.rounded_rectangle((x, y, x + bw, y + bh), 3, "#46565d", "#26343d")
        r.line((x + 3, y + 1, x + bw - 4, y + 1), "#62737a")
        r.line((x + 1, y + 3, x + 1, y + bh - 3), "#55666c")
    mask = Image.new("L", (w, h))
    ImageDraw.Draw(mask).polygon(cliff, 255)
    im.alpha_composite(Image.composite(rock, Image.new("RGBA", (w, h)), mask))
    # Grass over the top, with a ragged edge where it spills over the rock.
    d.polygon([(w, 46), (124, 44), (100, 50), (82, 58), (70, 64), (90, 62), (110, 56), (130, 52), (w, 52)], "#4f7a4f")
    d.polygon([(w, 44), (126, 42), (104, 47), (88, 53), (104, 51), (128, 47), (w, 47)], "#6f9a5a")
    for x in range(72, w, 5):
        y = 46 + (122 - x) // 4 if x < 122 else 46
        d.line((x, y + 3, x + 1, y + 6), "#3e6741")
    for x, y in ((130, 44), (142, 43), (156, 43), (112, 48), (98, 52)):
        d.point((x, y), "#9cbf6a")
        d.point((x + 1, y - 1), "#9cbf6a")
    # Foam where the waves meet the rocks.
    for x, y in ((16, 106), (26, 100), (38, 93), (52, 85), (64, 76)):
        d.line((x - 8, y + 2, x + 1, y + 2), "#b7d3d1")
        d.line((x - 4, y + 4, x + 5, y + 4), "#7fa8b0")
        d.point((x - 11, y + 1), "#7fa8b0")
    # The lighthouse: a tapered white tower with red bands.
    cx, base, top = 140, 46, 12
    for y in range(top, base):
        t = (y - top) / (base - top)
        half = round(5 + t * 3)
        band = ((y - top) // 6) % 2 == 1
        d.line((cx - half, y, cx + half, y), "#c4574a" if band else "#ffecd0")
        d.point((cx + half, y), "#9c4038" if band else "#cdbca2")
        d.point((cx + half - 1, y), "#9c4038" if band else "#d8c6a8")
        d.point((cx - half, y), INK)
        d.point((cx + half + 1, y), INK)
    d.rectangle((cx - 2, base - 8, cx + 1, base - 1), "#3b4950")
    d.rectangle((cx - 1, 26, cx, 29), "#26343d")
    # Gallery, lantern room and its warm light.
    d.rectangle((cx - 8, top - 1, cx + 8, top), "#26343d")
    d.rectangle((cx - 5, top - 8, cx + 5, top - 2), "#26343d")
    d.rectangle((cx - 4, top - 7, cx + 4, top - 3), "#ffd9a0")
    d.rectangle((cx - 2, top - 7, cx + 1, top - 3), "#fff1c8")
    d.line((cx, top - 7, cx, top - 3), "#f5bc79")
    d.polygon([(cx - 6, top - 9), (cx, top - 14), (cx + 6, top - 9)], "#8c3b36")
    d.point((cx, top - 15), "#26343d")
    # A soft dithered halo around the lantern.
    for y in range(top - 18, top + 6):
        for x in range(cx - 18, cx + 19):
            r = ((x - cx) ** 2 + ((y - (top - 5)) * 1.3) ** 2) ** .5
            if 7 < r < 17 and (x + y) % 2 == 0 and im.getpixel((x, y))[3] == 0:
                if r < 11 or (r < 15 and (x // 2 + y) % 2 == 0):
                    d.point((x, y), (255, 217, 160, 150 if r < 11 else 80))
    # A cottage beside the tower.
    d.rectangle((110, 34, 126, 45), "#d8c6a8")
    d.rectangle((110, 34, 110, 45), INK)
    d.polygon([(107, 34), (118, 26), (129, 34)], "#8c3b36", INK)
    d.rectangle((115, 38, 118, 41), "#ffd9a0")
    d.rectangle((121, 40, 124, 45), "#5a4636")
    return im


def clouds():
    """Two faint pixel clouds for the top corners of the page, side by side in one sheet."""
    im, d = art(128, 32)
    for ox, parts in ((0, ((4, 14, 30, 8), (14, 8, 18, 8), (26, 11, 22, 8), (40, 16, 18, 6))),
                      (64, ((2, 18, 26, 7), (12, 12, 20, 8), (28, 16, 30, 7), (46, 20, 12, 5)))):
        for x, y, w, h in parts:
            d.rounded_rectangle((ox + x, y, ox + x + w, y + h), 3, "#263f4c")
        for x, y, w, h in parts:
            d.line((ox + x + 3, y, ox + x + w - 3, y), "#2f4b58")
    return im


def icons(assets):
    """Snare (the game's own item icon), a gym badge and crossed swords, 16 px each."""
    im, d = art(48, 16)
    with Image.open(assets / "details.png") as details:
        im.alpha_composite(details.convert("RGBA").crop((0, 0, 16, 16)), (0, 0))
    # Gym badge: a round medal on a two-colour ribbon.
    x = 16
    d.polygon([(x + 3, 0), (x + 7, 0), (x + 9, 6), (x + 6, 8)], "#7ccbc0", INK)
    d.polygon([(x + 12, 0), (x + 8, 0), (x + 6, 6), (x + 9, 8)], "#ea9a7f", INK)
    d.ellipse((x + 2, 5, x + 13, 15), "#ffcf84", INK)
    d.ellipse((x + 4, 7, x + 11, 13), "#e2a36d")
    d.polygon([(x + 7, 7), (x + 8, 9), (x + 10, 10), (x + 8, 11), (x + 7, 13), (x + 6, 11), (x + 4, 10), (x + 6, 9)], "#fff1c8")
    # Crossed swords: steel blades with a lit edge, amber guards and brown grips.
    x = 32
    for flip in (False, True):
        def p(px, py):
            return (x + (15 - px if flip else px), py)
        d.line([p(2, 1), p(10, 9)], "#8fa3a8")
        d.line([p(1, 1), p(10, 10)], "#eef4f0")
        d.line([p(8, 12), p(12, 8)], "#f5bc79")
        d.line([p(9, 12), p(12, 9)], "#c98a52")
        d.line([p(11, 11), p(13, 13)], "#8a5a3c")
        d.point(p(14, 14), "#f5bc79")
    return im


# Pixel renditions of the Discord and GitHub marks beside their links. The page uses them as
# masks, so only their shape matters and they take the colour of the text beside them.
DISCORD = """
...##......##...
..############..
.##############.
.##############.
################
####...##...####
####...##...####
#####.####.#####
################
################
.####......####.
..##........##..
"""
GITHUB = """
.....######.....
...##########...
..############..
.###.######.###.
.###........###.
####........####
###..........###
###..........###
###..........###
####........####
.####......####.
.#..##....#####.
..##......####..
...###....###...
.....#....#.....
................
"""
PHONE = """
....########....
...##########...
...##......##...
...##......##...
...##......##...
...##......##...
...##......##...
...##......##...
...##......##...
...##......##...
...##########...
...####..####...
...##########...
....########....
................
................
"""
DESKTOP = """
################
################
##............##
##............##
##............##
##............##
##............##
##............##
################
################
.......##.......
.......##.......
....########....
....########....
................
................
"""
# One monster of each element, in the order login.html names them: Burr, Smog, Taffy, Watt,
# Nippy, Puffcap, Merrit and Suncup.
LINEUP = [2, 0, 14, 70, 56, 88, 78, 55]


def lineup(assets):
    """The game's own sprites of LINEUP side by side in 64x56 cells, as one image."""
    im = Image.new("RGBA", (64 * len(LINEUP), 56))
    for i, species in enumerate(LINEUP):
        with Image.open(assets / f"beast-{species}.png") as sprite:
            assert sprite.size == (64, 56), species
            im.alpha_composite(sprite.convert("RGBA"), (64 * i, 0))
    return im


def mark(drawing):
    rows = drawing.strip().splitlines()
    im = Image.new("RGBA", (len(rows[0]), len(rows)))
    for y, row in enumerate(rows):
        for x, c in enumerate(row):
            if c == "#":
                im.putpixel((x, y), (255, 255, 255, 255))
    return im


def wordmark(scale):
    """The page's LOWTIDE heading: Silkscreen at its native 8 px with one pixel of extra
    letter spacing, in the sunset's amber over two hard shadows, scaled to whole pixels."""
    font = ImageFont.truetype(str(FONT), 8)
    word = Image.new("L", (64, 12))
    d = ImageDraw.Draw(word)
    d.fontmode = "1"
    x = 0
    for c in "LOWTIDE":
        d.text((x, 0), c, 255, font)
        x += round(d.textlength(c, font)) + 1
    word = word.crop(word.getbbox())
    word = word.resize((word.width * scale, word.height * scale), Image.Resampling.NEAREST)
    shadow = scale // 2
    im = Image.new("RGBA", (word.width, word.height + 2 * shadow))
    for dy, color in ((2 * shadow, "#101d26"), (shadow, "#8c3b36"), (0, "#f5bc79")):
        im.paste(color, (0, dy), word)
    return im


def framed(shot, height):
    """A screenshot scaled to height, framed like the page's figures."""
    shot = shot.convert("RGB")
    shot = shot.resize((round(shot.width * height / shot.height), height), Image.Resampling.LANCZOS)
    pad, border = 4, 2
    w, h = shot.width + 2 * (pad + border), height + 2 * (pad + border)
    im, d = art(w, h + 6)
    d.rounded_rectangle((0, 6, w - 1, h + 5), 6, "#0d1820")
    d.rounded_rectangle((0, 0, w - 1, h - 1), 6, "#101d26", "#578077", border)
    im.paste(shot, (pad + border, pad + border))
    return im


def og(shots, scenery):
    """The 1200x630 image link previews show: the heading over two gameplay screenshots,
    above the page's coast at twice its pixel size."""
    w, h, px = 1200, 630, 2
    im = Image.new("RGBA", (w, h))
    # The page's sky gradient, measured in its pixels from the bottom.
    stops = [(56, "#6d6577"), (70, "#4d5468"), (100, "#33445a"), (150, "#23384a"), (220, "#1b2f3c"), (300, "#172932")]
    d = ImageDraw.Draw(im)
    for y in range(h):
        up = (h - y) / px
        lo = max([s for s in stops if s[0] <= up], default=stops[0], key=lambda s: s[0])
        hi = min([s for s in stops if s[0] >= up], default=stops[-1], key=lambda s: s[0])
        t = 0 if hi[0] == lo[0] else (up - lo[0]) / (hi[0] - lo[0])
        a, b = lpc.hexrgb(lo[1]), lpc.hexrgb(hi[1])
        d.line((0, y, w, y), tuple(round(a[i] + (b[i] - a[i]) * t) for i in range(3)))

    def scaled(sprite, k=px):
        return sprite.resize((sprite.width * k, sprite.height * k), Image.Resampling.NEAREST)

    cloud = scaled(scenery["clouds"])
    im.alpha_composite(cloud.crop((0, 0, 128, 64)), (-8, 120))
    im.alpha_composite(cloud.crop((128, 0, 256, 64)), (w - 112, 168))
    base = h - HEIGHT * px
    sea_tile = scaled(scenery["sea"])
    for x in range(0, w, sea_tile.width):
        im.alpha_composite(sea_tile, (x, base))
    im.alpha_composite(scaled(scenery["coast"]), (-40, base))
    light = scaled(scenery["lighthouse"])
    im.alpha_composite(light, (w - light.width, h - light.height))

    logo = wordmark(12)
    im.alpha_composite(logo, ((w - logo.width) // 2, 40))
    trailer, battle = (framed(Image.open(shots / f"landing-{n}.png"), 250) for n in ("trailer", "battle"))
    gap = 24
    x = (w - trailer.width - gap - battle.width) // 2
    im.alpha_composite(trailer, (x, 140))
    im.alpha_composite(battle, (x + trailer.width + gap, 140))
    return im.convert("RGB")


def main():
    assets, shots, out = Path(sys.argv[1]), Path(sys.argv[2]), Path(sys.argv[3])
    out.mkdir(parents=True, exist_ok=True)
    scenery = {"sea": sea(), "coast": coast(), "lighthouse": lighthouse(), "clouds": clouds()}
    for name, im in (*scenery.items(), ("icons", icons(assets)),
                     ("lineup", lineup(assets)), ("discord", mark(DISCORD)), ("github", mark(GITHUB)),
                     ("phone", mark(PHONE)), ("desktop", mark(DESKTOP))):
        save(im, out / f"{name}.png")
    og(shots, scenery).save(out / "og.png", optimize=True)


if __name__ == "__main__":
    main()
