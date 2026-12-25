"""Prepare Lowtide's overworld art from vendored Liberated Pixel Cup sheets.

Everything here reads art/upstream (see art/README.md) and writes small, game-ready
sheets. Upstream art stays untouched; this module only crops, recolours and combines it.
"""
import json
from pathlib import Path

from PIL import Image

ART = Path(__file__).resolve().parents[2] / "art"
UP = ART / "upstream"
T = 32


def sheet(path):
    return Image.open(UP / path).convert("RGBA")


def crop(im, x, y, w, h):
    return im.crop((x, y, x + w, y + h))


def hexrgb(s):
    s = s.lstrip("#")
    return tuple(int(s[i:i + 2], 16) for i in (0, 2, 4))


def pixels(im):
    """All pixels in row order (Pillow renamed getdata)."""
    return list(getattr(im, "get_flattened_data", im.getdata)())


def recolor(im, pairs):
    """Swap palette colours, allowing the generator's ±1 tolerance per channel."""
    table = {}
    for rgba in {c for _, c in im.getcolors(1 << 20)}:
        if rgba[3] == 0:
            continue
        for src, dst in pairs:
            if all(abs(a - b) <= 1 for a, b in zip(rgba[:3], src)):
                table[rgba] = dst + (rgba[3],)
                break
    if not table:
        return im
    out = im.copy()
    out.putdata([table.get(p, p) for p in pixels(im)])
    return out


# Person sheets hold the nine-frame walk cycle in each of four rows (up, left, down, right) and,
# in a tenth column, a breathing frame that alternates with the standing frame while idle.
P = 64
WALK_W = 9 * P
WAIST = 44


def breath(walk, idle, row):
    """The idle sheet's second frame when its first matches the walk's standing frame.

    LPC's idle stance can differ from the walk's (always when facing away, by more than a stray
    pixel or two of an arm), and a few layers have no idle sheet; there the upper body is lifted one
    pixel above the waist instead, so stopping never changes a character's stance.
    """
    stand = walk.crop((0, row * P, P, row * P + P))
    if idle is not None:
        rest, inhale = (idle.crop((x, row * P, x + P, row * P + P)) for x in (0, P))
        changed = sum(1 for a, b in zip(pixels(stand), pixels(rest)) if a != b)
        if changed <= 24:
            return inhale
    out = stand.copy()
    out.paste((0, 0, 0, 0), (0, 0, P, WAIST - 1))
    out.paste(stand.crop((0, 1, P, WAIST)), (0, 0))
    return out


def characters(save):
    from people import recipes
    data = recipes()
    palettes = {m: json.loads((UP / "ulpc" / "palette_definitions" / m / f"{m}_ulpc.json").read_text())
                for m in data["materials"]}

    def pairs(material, color):
        base = palettes[material][data["materials"][material]]
        return [(hexrgb(a), hexrgb(b)) for a, b in zip(base, palettes[material][color])]

    sheets = []
    for ch in data["characters"]:
        out = Image.new("RGBA", (WALK_W + P, 4 * P))
        idle = Image.new("RGBA", (2 * P, 4 * P))
        for layer in ch["layers"]:
            swap = []
            if "material" in layer:
                swap = pairs(layer["material"], layer["color"])
                if "eyes" in layer:
                    swap += pairs("eye", layer["eyes"])
            for name, dst, w in (("file", out, WALK_W), ("idle", idle, 2 * P)):
                if name in layer:
                    im = sheet("ulpc/spritesheets/" + layer[name])
                    dst.alpha_composite(recolor(im, swap).crop((0, 0, w, 4 * P)))
        complete = all("idle" in layer for layer in ch["layers"])
        for row in range(4):
            out.paste(breath(out, idle if complete else None, row), (WALK_W, row * P))
        save(out, ch["sheet"].removesuffix(".png"))
        sheets.append(out)
    return sheets


# LPC terrain rows plus a pale Snow row derived from Grass_Light, a turquoise Lagoon row
# derived from Water, a bleached white-sand row derived from Sand and then the upstream rows
# in LATER; scenery uses this order.
TERRAINS = ["Grass", "Grass_Light", "Grass_Dark", "Grass_Dead", "Sand", "Water", "Water_Green", "Dirt_Tan",
            "Earth_Cracked", "Stone_Tan", "Dirt_Brown"]
LATER = ["Stone_White", "Mudstone_Gray"]
VARIANTS = 4
ADJACENT = {0: (1, 2), 1: (0, 3), 2: (0, 3), 3: (1, 2)}


def terrain_tiles():
    """Map each terrain's corner mask (bit 0 NW, 1 NE, 2 SW, 3 SE) to upstream tiles."""
    import xml.etree.ElementTree as ET
    root = ET.parse(UP / "lpc-terrains" / "terrain-v7.tsx").getroot()
    names = [t.get("name") for t in root.find("terraintypes")]
    found = {n: {} for n in TERRAINS + LATER}
    for tile in root.findall("tile"):
        corners = (tile.get("terrain") or "").split(",")
        if len(corners) != 4:
            continue
        used = {c for c in corners if c}
        if len(used) != 1:
            continue
        name = names[int(used.pop())]
        if name in found:
            mask = sum(1 << i for i, c in enumerate(corners) if c)
            found[name].setdefault(mask, []).append(int(tile.get("id")))
    return found


def lagoon(im):
    """Shift the blue water in im to shallow turquoise, leaving its rocky rims alone."""
    import colorsys
    out = im.copy()
    data = []
    for r, g, b, a in pixels(im):
        h, s, v = colorsys.rgb_to_hsv(r / 255, g / 255, b / 255)
        if a and 0.4 < h < 0.75 and s > 0.3:
            r, g, b = (round(c * 255) for c in colorsys.hsv_to_rgb(0.51 + (h - 0.56) / 2, s * 0.85, min(1, v * 1.12 + 0.04)))
        data.append((r, g, b, a))
    out.putdata(data)
    return out


def white_sand(im):
    """Bleach golden sand toward the pale quartz sand of a Carmel beach."""
    out = im.copy()
    out.putdata([(min(255, (r * 3 + 250) // 4 + 6), min(255, (g * 3 + 246) // 4 + 6), min(255, (b * 3 + 232) // 4 + 14), a)
                 if a else (0, 0, 0, 0) for r, g, b, a in im.getdata()])
    return out


def terrain(save):
    src = sheet("lpc-terrains/terrain-v7.png")
    cols = src.width // T

    def tile(i):
        return crop(src, i % cols * T, i // cols * T, T, T)

    atlas = Image.new("RGBA", ((16 + VARIANTS) * T, (len(TERRAINS) + 3 + len(LATER)) * T))
    rows = list(enumerate(TERRAINS)) + [(len(TERRAINS) + 3 + i, n) for i, n in enumerate(LATER)]
    found = terrain_tiles()
    for row, name in rows:
        masks = found[name]
        for mask in range(1, 16):
            if mask in masks:
                atlas.paste(tile(masks[mask][0]), (mask * T, row * T))
                continue
            # Upstream omits a few inner corners; build them from quadrants of tiles that agree locally.
            for q in range(4):
                need = (q,) + ADJACENT[q]
                donor = next(ids[0] for m, ids in sorted(masks.items())
                             if all((m >> b & 1) == (mask >> b & 1) for b in need))
                qx, qy = q % 2 * 16, q // 2 * 16
                atlas.paste(crop(tile(donor), qx, qy, 16, 16), (mask * T + qx, row * T + qy))
        full = masks[15]
        for v in range(VARIANTS):
            atlas.paste(tile(full[v % len(full)]), ((16 + v) * T, row * T))
    snow = atlas.crop((0, T, atlas.width, 2 * T))
    snow.putdata([
        (max(0, shade - 8), shade, min(255, shade + 10), a) if a else (0, 0, 0, 0)
        for r, g, b, a in snow.getdata()
        for shade in [160 + (r + g + b) * 95 // (3 * 255)]
    ])
    atlas.paste(snow, (0, len(TERRAINS) * T))
    water_row = TERRAINS.index("Water") * T
    atlas.paste(lagoon(atlas.crop((0, water_row, atlas.width, water_row + T))), (0, (len(TERRAINS) + 1) * T))
    sand_row = TERRAINS.index("Sand") * T
    atlas.paste(white_sand(atlas.crop((0, sand_row, atlas.width, sand_row + T))), (0, (len(TERRAINS) + 2) * T))
    save(atlas, "terrain")
    return atlas


def trim(im, box):
    """Crop to the opaque pixels inside box (x0, y0, x1, y1)."""
    c = im.crop(box)
    b = c.getbbox()
    return c.crop(b) if b else c


# Props are tall, depth-sorted objects. Each sits in a PROP_W x PROP_H cell with its foot at
# (PROP_W/2, PROP_H - 8); internal/scenery uses the same indices and cell size.
PROP_W, PROP_H, PROP_COLS = 128, 176, 8
MED = "lpc-medieval-decorations/decorations-medieval.png"
BOX = "lpc-containers/container.png"
# name: (sheet, search box, pixels from the trimmed bottom up to the foot)
PROPS = [
    ("palm", "lpc-beach-desert/beach-desert.png", (0, 256, 96, 384), 10),
    ("palm2", "lpc-beach-desert/beach-desert.png", (100, 256, 192, 384), 10),
    ("palm-tall", "lpc-beach-desert/beach-desert.png", (384, 256, 480, 420), 12),
    ("palm-tall2", "lpc-beach-desert/beach-desert.png", (480, 256, 576, 420), 12),
    ("tree-round", "lpc-trees/trees-green.png", (128, 100, 224, 224), 10),
    ("tree-oak", "lpc-trees/trees-green.png", (228, 100, 318, 222), 10),
    ("tree-small", "lpc-trees/trees-green.png", (64, 0, 128, 98), 6),
    ("tree-tall", "lpc-trees/trees-green.png", (128, 350, 224, 500), 10),
    ("conifer", "lpc-trees/trees-green.png", (64, 352, 128, 510), 8),
    ("conifer-slim", "lpc-trees/trees-green.png", (0, 228, 64, 350), 6),
    ("cypress", "lpc-trees/trees-green.png", (64, 226, 160, 352), 10),
    ("bush", "lpc-trees/trees-green.png", (196, 4, 252, 64), 6),
    ("bush-small", "lpc-trees/trees-green.png", (8, 8, 58, 64), 6),
    ("saguaro", "lpc-beach-desert/beach-desert.png", (352, 126, 416, 258), 6),
    ("saguaro2", "lpc-beach-desert/beach-desert.png", (416, 126, 480, 258), 6),
    ("cactus", "lpc-beach-desert/beach-desert.png", (484, 126, 546, 220), 6),
    ("prickly-pear", "lpc-beach-desert/beach-desert.png", (138, 128, 192, 194), 4),
    ("boulder", "lpc-rocks/rocks.png", (0, 776, 64, 828), 6),
    ("boulder2", "lpc-rocks/rocks.png", (64, 778, 126, 828), 6),
    ("rock-pile", "lpc-rocks/rocks.png", (128, 836, 192, 898), 6),
    ("rock-round", "lpc-rocks/rocks.png", (388, 898, 442, 958), 6),
    ("rock-big", "lpc-rocks/rocks.png", (286, 772, 386, 864), 8),
    ("boulder-gray", "lpc-rocks/rocks.png", (0, 264, 64, 316), 6),
    ("rock-pile-gray", "lpc-rocks/rocks.png", (128, 324, 192, 386), 6),
    ("cattails", "lpc-flowers-plants-fungi-wood/plants.png", (32, 420, 64, 480), 2),
    ("cattails2", "lpc-flowers-plants-fungi-wood/plants.png", (64, 420, 97, 480), 2),
    ("reeds", "lpc-flowers-plants-fungi-wood/plants.png", (97, 424, 128, 478), 2),
    ("tall-grass", "lpc-flowers-plants-fungi-wood/plants.png", (128, 416, 160, 448), 0),
    ("tall-grass2", "lpc-flowers-plants-fungi-wood/plants.png", (160, 416, 192, 448), 0),
    ("signpost", None, None, 2),
    # Authored town decorations (internal/game DecorSpan): pieces two tiles wide are shifted
    # half a tile right, so they cover their anchor tile and the next one.
    ("bench", MED, (192, 1088, 256, 1122), 2, 16),
    ("lamp", None, None, 2),
    ("fountain", MED, (0, 512, 64, 576), 2, 16),
    ("well", MED, (448, 416, 512, 512), 2, 16),
    ("statue", MED, (0, 288, 32, 352), 2),
    ("table", MED, (256, 1088, 320, 1124), 2, 16),
    ("barrels", BOX, (64, 0, 128, 64), 3, 16),
    ("crates", BOX, (0, 544, 64, 608), 3, 16),
    ("sacks", BOX, (96, 800, 160, 856), 3, 16),
    ("urns", BOX, (448, 1168, 512, 1216), 3, 16),
    ("hay", MED, (0, 736, 64, 768), 3, 16),
    ("firewood", MED, (448, 640, 512, 704), 3, 16),
    ("stall-orange", None, None, 2, 16),
    ("stall-green", None, None, 2, 16),
    ("stall-blue", None, None, 2, 16),
    ("boat", "lpc-rowboat/rowboat.png", (0, 0, 96, 64), 8),
    ("pot-flowers", None, None, 2),
    ("pot-flowers2", None, None, 2),
    ("bush-snow", None, None, 6),
    ("bush-small-snow", None, None, 6),
]


def signpost():
    """A street pole with a blue information sign, assembled from LPC Modern Streets."""
    poles = sheet("lpc-modern-streets/sign_poles.png")
    base = sheet("lpc-modern-streets/traffic_sign_base.png")
    icons = sheet("lpc-modern-streets/traffic_signs_pictograms.png")
    im = Image.new("RGBA", (32, 128))
    im.alpha_composite(crop(poles, 32, 16, 32, 128))
    sign = crop(base, 224, 32, 32, 32)
    sign.alpha_composite(crop(icons, 96, 64, 32, 32))
    im.alpha_composite(sign, (0, 14))
    return im.crop(im.getbbox())


def lamp():
    """A lit lantern from LPC Medieval Decorations on a slim iron post."""
    lantern = trim(sheet(MED), (416, 64, 448, 96))
    im = Image.new("RGBA", (lantern.width, lantern.height + 44))
    im.alpha_composite(lantern)
    cx = lantern.width // 2
    for y in range(lantern.height - 2, im.height):
        for dx, c in ((-2, (38, 36, 44)), (-1, (70, 70, 84)), (0, (96, 98, 112)), (1, (38, 36, 44))):
            im.putpixel((cx + dx, y), c + (255,))
    for dx in range(-4, 4):
        for y in range(im.height - 4, im.height):
            im.putpixel((cx + dx, y), (38, 36, 44, 255) if dx in (-4, 3) or y == im.height - 1 else (70, 70, 84, 255))
    return im


def stall(awning):
    """A two-tile market stall: a striped awning on posts over a wooden counter."""
    im = Image.new("RGBA", (64, 128))
    im.alpha_composite(crop(sheet(MED), awning, 800, 64, 64))
    im.alpha_composite(crop(sheet(MED), awning, 896, 64, 32), (0, 64))
    im.alpha_composite(crop(sheet(MED), 32, 928, 64, 32), (0, 96))
    return im.crop(im.getbbox())


def potted(pot, flower):
    """A clay pot from LPC Containers planted with a flowering shrub from the plants sheet."""
    vase = trim(sheet(BOX), (pot * 32, 1120, pot * 32 + 32, 1152))
    bloom = trim(sheet("lpc-flowers-plants-fungi-wood/plants.png"), flower)
    im = Image.new("RGBA", (32, vase.height + bloom.height - 8))
    im.alpha_composite(bloom, ((32 - bloom.width) // 2, 0))
    im.alpha_composite(vase, ((32 - vase.width) // 2, im.height - vase.height))
    return im.crop(im.getbbox())


def frosted(box):
    """An LPC bush dusted with snow: the top few pixels of each column turn white, shaded
    blue-grey where they meet the leaves."""
    im = trim(sheet("lpc-trees/trees-green.png"), box)
    px = im.load()
    for x in range(im.width):
        depth = 0
        for y in range(im.height):
            r, g, b, a = px[x, y]
            if a < 128:
                depth = 0
                continue
            if depth < 3 and (depth < 2 or (x + y) % 3):
                lit = (236, 242, 250) if depth == 0 else (214, 224, 238)
                px[x, y] = lit + (a,) if depth < 2 else (176, 192, 212, a)
            depth += 1
    return im


SPECIAL = {
    "signpost": signpost, "lamp": lamp,
    "stall-orange": lambda: stall(192), "stall-green": lambda: stall(352), "stall-blue": lambda: stall(32),
    "pot-flowers": lambda: potted(4, (1, 161, 32, 192)), "pot-flowers2": lambda: potted(2, (65, 161, 96, 192)),
    "bush-snow": lambda: frosted((196, 4, 252, 64)), "bush-small-snow": lambda: frosted((8, 8, 58, 64)),
}


def props(save):
    atlas = Image.new("RGBA", (PROP_COLS * PROP_W, (len(PROPS) + PROP_COLS - 1) // PROP_COLS * PROP_H))
    for i, (name, path, box, foot, *shift) in enumerate(PROPS):
        im = SPECIAL[name]() if name in SPECIAL else trim(sheet(path), box)
        x = i % PROP_COLS * PROP_W + (PROP_W - im.width) // 2 + sum(shift)
        y = i // PROP_COLS * PROP_H + PROP_H - 8 - im.height + foot
        assert im.width <= PROP_W and im.height - foot <= PROP_H - 8, name
        atlas.alpha_composite(im, (x, max(i // PROP_COLS * PROP_H, y)))
    save(atlas, "props")
    return atlas


# Flat 32x32 decorations painted into the ground; indices match internal/scenery.
DECALS = [
    ("lpc-flowers-plants-fungi-wood/plants.png", (6, 5, 23, 27)),
    ("lpc-flowers-plants-fungi-wood/plants.png", (39, 4, 56, 26)),
    ("lpc-flowers-plants-fungi-wood/plants.png", (168, 8, 184, 22)),
    ("lpc-flowers-plants-fungi-wood/plants.png", (8, 40, 24, 54)),
    ("lpc-flowers-plants-fungi-wood/plants.png", (103, 10, 120, 20)),
    ("lpc-flowers-plants-fungi-wood/plants.png", (169, 74, 183, 85)),
    ("lpc-flowers-plants-fungi-wood/plants.png", (1, 161, 32, 192)),
    ("lpc-flowers-plants-fungi-wood/plants.png", (32, 161, 64, 192)),
    ("lpc-flowers-plants-fungi-wood/plants.png", (65, 161, 96, 192)),
    ("lpc-flowers-plants-fungi-wood/plants.png", (192, 429, 224, 446)),
    ("lpc-flowers-plants-fungi-wood/plants.png", (256, 429, 288, 446)),
    ("lpc-flowers-plants-fungi-wood/plants.png", (34, 484, 63, 512)),
    ("lpc-flowers-plants-fungi-wood/plants.png", (66, 487, 92, 504)),
    ("lpc-flowers-plants-fungi-wood/plants.png", (32, 513, 64, 568)),
    ("lpc-beach-desert/beach-desert.png", (0, 0, 64, 40)),
    ("lpc-beach-desert/beach-desert.png", (64, 0, 128, 40)),
    ("lpc-rocks/rocks.png", (256, 836, 288, 860)),
    ("lpc-rocks/rocks.png", (322, 870, 382, 892)),
    ("lpc-rocks/rocks.png", (258, 864, 320, 896)),
    ("lpc-rocks/rocks.png", (98, 930, 128, 960)),
]


def decals(save):
    atlas = Image.new("RGBA", (len(DECALS) * T, T))
    for i, (path, box) in enumerate(DECALS):
        im = trim(sheet(path), box)
        if im.width > T or im.height > T:
            im = im.crop((0, 0, min(T, im.width), min(T, im.height)))
        atlas.alpha_composite(im, (i * T + (T - im.width) // 2, (T - im.height) // 2))
    save(atlas, "decals")
    return atlas


def nine(block, mask):
    """Pick a 32px tile from a 3x3 block by its open sides (bit 0 N, 1 E, 2 S, 3 W)."""
    n, e, s, w = (mask >> i & 1 for i in range(4))
    col = 1 if e and w else (0 if e else 2) if e or w else 1
    row = 1 if n and s else (0 if s else 2) if n or s else 1
    return crop(block, col * T, row * T, T, T)


def quarters(src, x0, y0, mask):
    """Build a 32px tile from 16px pieces of a 64px square patch at (x0, y0); bit 0 N, 1 E, 2 S, 3 W."""
    n, e, s, w = (mask >> i & 1 for i in range(4))
    out = Image.new("RGBA", (T, T))
    for qx, open_x in ((0, w), (1, e)):
        for qy, open_y in ((0, n), (1, s)):
            px = 16 + 16 * qx if open_x else 48 * qx
            py = 16 + 16 * qy if open_y else 48 * qy
            out.alpha_composite(crop(src, x0 + px, y0 + py, 16, 16), (qx * 16, qy * 16))
    return out


# ground.png: 32px pieces painted under props; indices match internal/scenery.
G_ASPHALT, G_LANE, G_WALK, G_MAT, G_FLOOR, G_WALL, G_TRIM, G_RUG = 0, 1, 2, 18, 66, 69, 72, 86
G_ARROW = 87  # road arrows pointing off the map, by game side: south, west, east, north
G_PLAZA = 96  # three paving styles of 16 corner autotiles each, then the boardwalk's 16
G_DECK = 144
G_PLAZA2 = 160  # paving styles from the fourth on
# Cream pavers, tan cobbles and grey flagstones, then (from G_PLAZA2) terracotta herringbone
# and pale cobblestones, in floors.png.
PAVING_SHAPE = "Stone_Tan"  # paving edges follow this terrain's transitions; scenery's foam uses its row too
PAVING = [(384, 1632), (768, 1728), (704, 1792), (320, 1760), (768, 1664)]
MATS = [(3, 7), (3, 12), (3, 2)]  # 3x3 carpets in floors.png for the water, grass and fire gyms
GYM_FLOORS = [(6, 35), (6, 37), (0, 37)]
GYM_WALLS = [(29, 21), (25, 21), (17, 21)]


def ground(save, terrain_atlas):
    streets = sheet("lpc-modern-streets/sidewalk_terrain.png")
    floors = sheet("lpc-floors/floors.png")
    walls = sheet("lpc-walls/walls.png")
    atlas = Image.new("RGBA", (16 * T, 12 * T))

    def put(i, im):
        atlas.alpha_composite(im, (i % 16 * T, i // 16 * T))

    put(G_ASPHALT, sheet("lpc-modern-streets/base_road_tile.png"))
    markings = sheet("lpc-modern-streets/traffic_markings.png")
    put(G_LANE, crop(markings, 64, 96, T, T))
    down = crop(markings, 262, 32, 20, 10)
    down.putalpha(down.getchannel("A").point(lambda a: a * 3 // 4))
    for side, turn in enumerate((None, Image.Transpose.ROTATE_270, Image.Transpose.ROTATE_90, Image.Transpose.ROTATE_180)):
        arrow = down.transpose(turn) if turn else down
        tile = Image.new("RGBA", (T, T))
        tile.alpha_composite(arrow, ((T - arrow.width) // 2, (T - arrow.height) // 2))
        put(G_ARROW + side, tile)
    for mask in range(16):
        put(G_WALK + mask, quarters(streets, 16, 16, mask))
        for k, (cx, cy) in enumerate(MATS):
            put(G_MAT + 16 * k + mask, nine(crop(floors, cx * T, cy * T, 3 * T, 3 * T), mask))
    for k in range(3):
        put(G_FLOOR + k, crop(floors, GYM_FLOORS[k][0] * T, GYM_FLOORS[k][1] * T, T, T))
        put(G_WALL + k, crop(walls, GYM_WALLS[k][0] * T, GYM_WALLS[k][1] * T, T, T))
    # Wall tops: the outer trim ring (row by row), inner corners (NW, NE, SW, SE) and plain fill.
    for i in range(9):
        put(G_TRIM + i, crop(walls, i % 3 * T, (7 + i // 3) * T, T, T))
    for i in range(4):
        put(G_TRIM + 9 + i, crop(walls, (1 + i % 2) * T, (5 + i // 2) * T, T, T))
    put(G_TRIM + 13, Image.new("RGBA", (T, T), walls.getpixel((T + 16, 5 * T + 20))))
    put(G_RUG, crop(floors, 5 * T, 27 * T, T, T))
    row = TERRAINS.index(PAVING_SHAPE) * T
    for k, (px, py) in enumerate(PAVING):
        for mask in range(1, 16):
            shape = crop(terrain_atlas, mask * T, row, T, T)
            put((G_PLAZA + 16 * k if k < 3 else G_PLAZA2 + 16 * (k - 3)) + mask, paving(crop(floors, px, py, T, T), shape))
    for mask in range(16):
        put(G_DECK + mask, deck(floors, mask))
    save(atlas, "ground")
    return atlas


# fences.png: one row of 16 autotiles per style, indexed by the sides that continue the line
# (bit 0 N, 1 E, 2 S, 3 W) like ground.png's sidewalks; internal/scenery uses the same rows.
FENCES = ["hedge", "Fence 4_Picket", "Fence 1_Beam", "Fence 5_Rope", "Fence 8_Rock"]


def wang_fence(name):
    """The 32px pieces of one fence wangset in fence_medieval.tsx, keyed by connected sides."""
    import xml.etree.ElementTree as ET
    root = ET.parse(UP / "lpc-medieval-decorations/fence_medieval.tsx").getroot()
    src = sheet("lpc-medieval-decorations/fence_medieval.png")
    pieces = {}
    for ws in root.iter("wangset"):
        if ws.get("name") != name:
            continue
        for wt in ws.iter("wangtile"):
            tid, wid = int(wt.get("tileid")), int(wt.get("wangid"), 16)
            nib = [wid >> (4 * i) & 15 for i in range(8)]
            mask = sum(1 << bit for bit, i in enumerate((0, 2, 4, 6)) if nib[i] == 1)
            pieces[mask] = crop(src, tid % 16 * T, tid // 16 * T, T, T)
    return pieces


def hedge_pieces():
    """Clipped hedge autotiles cut from the plants sheet's hedge blocks."""
    plants = sheet("lpc-flowers-plants-fungi-wood/plants.png")
    horiz = crop(plants, 256, 896, 64, 32)   # a two-tile hedge, left and right ends
    vert = crop(plants, 224, 896, 32, 64)    # a two-tile hedge, top and bottom ends
    single = crop(plants, 256, 928, 32, 32)
    mid_h = crop(horiz, 16, 0, T, T)
    mid_v = crop(vert, 0, 16, T, T)
    pieces = {0: single, 2: crop(horiz, 0, 0, T, T), 8: crop(horiz, 32, 0, T, T), 10: mid_h,
              4: crop(vert, 0, 0, T, T), 1: crop(vert, 0, 32, T, T), 5: mid_v}
    return pieces


def fences(save):
    atlas = Image.new("RGBA", (16 * T, len(FENCES) * T))
    for row, name in enumerate(FENCES):
        pieces = hedge_pieces() if name == "hedge" else wang_fence(name)
        for mask in range(16):
            # Missing combinations borrow the piece sharing the most sides, horizontal first.
            best = max(pieces, key=lambda m: (-bin(m ^ mask).count("1"), bool(m & 10)))
            atlas.alpha_composite(pieces[best], (mask * T, row * T))
    save(atlas, "fences")
    return atlas


def shade(c, f):
    return tuple(min(255, int(v * f)) for v in c[:3]) + (255,)


def paving(tex, shape):
    """Paving cut to a terrain transition piece's outline, edged with a curb along the cut.

    Like terrain pieces, paving pieces sit on the corner grid, half a tile off the map's tiles,
    so the texture is shifted half a tile to stay aligned with the tiles it paves.
    """
    from PIL import ImageChops, ImageFilter
    tex = ImageChops.offset(tex, T // 2, T // 2)
    land = shape.getchannel("A").point(lambda a: 255 if a >= 128 else 0)
    # Close pinholes and drop stray specks, as the shoreline foam does, so the edge is one clean line.
    land = land.filter(ImageFilter.MaxFilter(3)).filter(ImageFilter.MinFilter(3))
    land = land.filter(ImageFilter.MinFilter(3)).filter(ImageFilter.MaxFilter(3))
    # The curb is the texture's own mortar: the average of its darkest fifth, a shade darker.
    dim = sorted(pixels(tex), key=lambda p: p[0] * 3 + p[1] * 6 + p[2])[:T * T // 5]
    curb = shade(tuple(sum(p[i] for p in dim) // len(dim) for i in range(3)), 0.85)

    def inside(x, y):
        # The outline continues into the neighbouring piece; past the border, assume it goes on.
        return land.getpixel((min(T - 1, max(0, x)), min(T - 1, max(0, y)))) > 0

    im = Image.new("RGBA", (T, T))
    for y in range(T):
        for x in range(T):
            if not inside(x, y):
                continue
            edge = not all(inside(x + dx, y + dy) for dx in (-1, 0, 1) for dy in (-1, 0, 1))
            im.putpixel((x, y), curb if edge else tex.getpixel((x, y)))
    return im


def deck(floors, mask):
    """Boardwalk planks; open sides get a dark rim and the south side shows the deck's beam."""
    n, e, s_, w = (mask >> i & 1 for i in range(4))
    vertical = (n or s_) and not (e or w)
    im = crop(floors, 7 * T if vertical else 6 * T, (37 if vertical else 38) * T, T, T)
    rim, beam = (58, 36, 22, 255), (96, 62, 38, 255)
    for i in range(T):
        if not n:
            im.putpixel((i, 0), rim)
        if not w:
            im.putpixel((0, i), rim)
        if not e:
            im.putpixel((T - 1, i), rim)
        if not s_:
            for d in range(1, 6):
                im.putpixel((i, T - d), rim if d in (1, 5) else beam)
    return im


def water(save):
    """Drifting highlights lifted from each water tile; drawn over open water in four frames."""
    src = sheet("lpc-terrains/terrain-v7.png")
    cols = src.width // T
    full = terrain_tiles()
    atlas = Image.new("RGBA", (4 * T, 3 * T))
    for row, name in enumerate(("Water", "Water_Green", "Lagoon")):
        i = full[name.replace("Lagoon", "Water")][15][0]
        base = crop(src, i % cols * T, i // cols * T, T, T)
        if name == "Lagoon":
            base = lagoon(base)
        lum = sorted(r * 3 + g * 6 + b for r, g, b, _ in pixels(base))
        cut = lum[len(lum) * 4 // 5]
        glint = Image.new("RGBA", (T, T))
        for y in range(T):
            for x in range(T):
                r, g, b, _ = base.getpixel((x, y))
                if r * 3 + g * 6 + b >= cut:
                    glint.putpixel((x, y), ((r + 255) // 2, (g + 255) // 2, (b + 255) // 2, 150))
        for f in range(4):
            dx, dy = f * 8, f * 4 % T
            frame = Image.new("RGBA", (T, T))
            for ox in (0, -T):
                for oy in (0, -T):
                    frame.paste(glint, (dx + ox, dy + oy), glint)
            atlas.paste(frame, (f * T, row * T))
    save(atlas, "water")
    return atlas


ROOF_SHAPES = {  # (first canvas row, roof tile ids from the upstream preview map, minus firstgid 1025)
    "hip": (0, [[0, 0, 769, 0, 0], [576, 577, 834, 579, 580], [640, 705, 706, 707, 644], [705, 706, 706, 706, 707]]),
    "flat": (1, [[577, 961, 962, 963, 579], [641, 1089, 1090, 1091, 643], [705, 706, 706, 706, 707]]),
    "steep": (0, [[832, 961, 962, 963, 836], [896, 1089, 1090, 1091, 900], [960, 706, 706, 706, 964],
                  [1024, 706, 706, 706, 1028]]),
    "gambrel": (1, [[897, 898, 898, 898, 899], [321, 322, 322, 322, 323], [1216, 706, 706, 706, 1220],
                    [1281, 1282, 1282, 1282, 1283]]),
}
ROOF_COLORS = ["slate", "gray", "blue", "green", "red", "brown", "cream", "charcoal", "maroon", "teal"]
# Wall materials: (sheet, left column, top row, columns wide) of a block whose rows are the
# wall's top, middle and base; four-column blocks alternate their two middle columns.
WALLS = {
    "brick": ("lpc-roofs/colonial.png", 0, 0, 3), "cream": ("lpc-roofs/colonial.png", 18, 0, 3),
    "blue": ("lpc-roofs/colonial.png", 25, 0, 3), "yellow": ("lpc-roofs/colonial.png", 18, 7, 3),
    "green": ("lpc-roofs/colonial.png", 25, 7, 3),
    "adobe": ("lpc-walls/walls.png", 40, 20, 3), "stucco": ("lpc-walls/walls.png", 52, 20, 3),
    "plaster": ("lpc-walls/walls.png", 40, 29, 3), "arches": ("lpc-walls/walls.png", 8, 23, 4),
    "redbrick": ("lpc-walls/walls.png", 16, 26, 4), "timber": ("lpc-walls/walls.png", 24, 26, 4),
    "gray": ("lpc-walls/walls.png", 56, 20, 3), "logs": ("lpc-walls/walls.png", 16, 62, 4),
    "stone": ("lpc-walls/walls.png", 40, 26, 3),
}
BUILDINGS = json.loads((ART.parent / "internal/game/buildings.json").read_text())
RISE = 3  # rows of roof art above a footprint, game.BuildingRise


def text_board(text, color, width):
    from PIL import ImageDraw, ImageFont
    floors = sheet("lpc-floors/floors.png")
    board = crop(floors, 0, 38 * T, width, 14)
    d = ImageDraw.Draw(board)
    d.rectangle((0, 0, width - 1, 13), outline=(59, 36, 22, 255))
    d.fontmode = "1"
    font = ImageFont.truetype(str(ART.parent / "internal/client/fonts/Silkscreen-Regular.ttf"), 8)
    w = d.textlength(text, font=font)
    d.text(((width - w) / 2, 2), text, font=font, fill=(40, 26, 18, 255))
    d.text(((width - w) / 2 - 1, 1), text, font=font, fill=color)
    return board


def stretch(row, w):
    """Widen or narrow a five-column roof row to w columns, repeating its middle tile."""
    return row[:2] + [row[2]] * (w - 4) + row[3:] if w >= 4 else [row[0], row[2], row[4]][:w]


def building(spec, windows=(), door=None, sign=None, extras=()):
    """Paint a building as wide as its footprint and RISE rows taller, base on the bottom row."""
    w, h, r = spec["w"], spec["h"], spec.get("r", 2)
    roofs = sheet("lpc-roofs/roofs.png")
    im = Image.new("RGBA", (w * T, (h + RISE) * T))
    path, wx, wy, span = WALLS[spec["wall"]]
    walls = sheet(path)
    rows = h - r + 1
    for row in range(rows):
        src_row = 0 if row == 0 else 2 if row == rows - 1 else 1
        for col in range(w):
            c = 0 if col == 0 else span - 1 if col == w - 1 else 1 + (col - 1) % (span - 2)
            im.alpha_composite(crop(walls, (wx + c) * T, (wy + src_row) * T, T, T), (col * T, (r + RISE - 1 + row) * T))
    for x, y, box in windows:
        im.alpha_composite(trim(parts_sheet(), box), (x, y))
    if door is not None:
        piece = trim(parts_sheet(), door[1])
        im.alpha_composite(piece, (door[0] * T + (T - piece.width) // 2, im.height - piece.height - 3))
    if spec["roof"] == "fort":
        battlements(im, walls, wx, wy, span, w, r)
        top, rows_ = 0, []
    else:
        top, rows_ = ROOF_SHAPES[spec["roof"]]
    rows_ = [list(x) for x in rows_]
    rep = 3 if spec["roof"] == "hip" else 1
    want = len(rows_) + r - 2
    while rows_ and len(rows_) < want:
        rows_.insert(rep, rows_[rep])
    while len(rows_) > want and len(rows_) > 2:
        del rows_[rep]
    k = ROOF_COLORS.index(spec["color"]) * 5
    for ri, ids in enumerate(rows_):
        for col, i in enumerate(stretch(ids, w)):
            if i:
                x, y = i % 64 + k, i // 64
                im.alpha_composite(crop(roofs, x * T, y * T, T, T), (col * T, (top + ri) * T))
    if sign:
        board = text_board(*sign)
        im.alpha_composite(board, ((im.width - board.width) // 2, (r + RISE - 1) * T + 4))
    for piece, x, y in extras:
        im.alpha_composite(piece, (x, y))
    return im


def battlements(im, walls, wx, wy, span, w, r):
    """A fort's roof: a flagstone rampart walk between a crenellated back parapet and the
    front wall's crenellated top, drawn from the wall material in place of roof tiles."""
    floors = sheet("lpc-floors/floors.png")
    walk = crop(floors, 704, 1792, T, T)
    first, last = 1, r + RISE - 1  # canvas rows of the back parapet and the front wall's top
    for row in range(first + 1, last):
        for col in range(w):
            im.alpha_composite(walk, (col * T, row * T))
    for row in (first, last):
        for col in range(w):
            c = 0 if col == 0 else span - 1 if col == w - 1 else 1 + (col - 1) % (span - 2)
            block = crop(walls, (wx + c) * T, wy * T, T, T)
            # Merlons: notch the top third of each parapet tile's right half.
            for x in range(18, T - 2):
                for y in range(10):
                    block.putpixel((x, y), (0, 0, 0, 0))
            if row == last:
                im.paste(walk, (col * T, row * T))
            im.alpha_composite(block, (col * T, row * T))
    shadow = Image.new("RGBA", (w * T, 4), (24, 20, 18, 90))
    im.alpha_composite(shadow, (0, (first + 1) * T))


def parts_sheet():
    return sheet("lpc-windows-doors/windows-doors.png")


def hospital_sign():
    base = sheet("lpc-modern-streets/traffic_sign_base.png")
    icons = sheet("lpc-modern-streets/traffic_signs_pictograms.png")
    sign = crop(base, 192, 32, T, T)
    sign.alpha_composite(crop(icons, 224, 32, T, T))
    return sign.crop(sign.getbbox())


DOOR_OPEN = (528, 640, 560, 704)
DOOR_WOOD = (528, 512, 560, 568)
DOOR_WHITE = (592, 512, 624, 560)
WIN_WIDE = (16, 120, 80, 168)
WIN_SHOP = (516, 196, 606, 252)
WIN_CURTAIN = (224, 288, 256, 334)
WIN_SMALL = (96, 120, 128, 168)
FIRE, LEAF, TIDE = (255, 176, 105, 255), (186, 240, 150, 255), (160, 226, 255, 255)
SPARK, SKY = (255, 228, 110, 255), (200, 205, 255, 255)
CLINIC, SHOP = (255, 190, 205, 255), (255, 224, 140, 255)
TINTS = {"fire": FIRE, "leaf": LEAF, "tide": TIDE, "spark": SPARK, "sky": SKY}
LABELS = {"lodge": "LODGE"}


def town_building(spec):
    """Dress a building for its kind: clinics and shops get a front door between their windows,
    and so do gyms, the fort and the lodge. Every door is drawn shut; the doors riders can enter
    swing open over it with frames from doors.png (see motion.py)."""
    w, h, r = spec["w"], spec["h"], spec.get("r", 2)
    aw, ah = w * T, (h + RISE) * T
    door = spec.get("door", w // 2)
    kind = spec["kind"]
    plain = (230, 215, 177, 255)
    if kind in ("clinic", "shop"):
        # A window fills the wall on each side of the door: the shop's display window where
        # there is room for it, a wide one or a small one elsewhere.
        wins = []
        for lo, hi in ((0, door * T), ((door + 1) * T, aw)):
            span = hi - lo
            if kind == "shop" and span >= 100:
                box, y = WIN_SHOP, ah - 64
            elif span >= 72:
                box, y = WIN_WIDE, ah - 72
            elif span >= 40:
                box, y = WIN_SMALL, ah - 64
            else:
                continue
            wins.append((lo + (span - (box[2] - box[0])) // 2, y, box))
        if kind == "shop":
            return building(spec, windows=wins, door=(door, DOOR_WOOD), sign=("SHOP", SHOP, 44))
        return building(spec, windows=wins, door=(door, DOOR_WOOD), sign=("CLINIC", CLINIC, 52),
                        extras=[(hospital_sign(), aw - 30, ah - 3 * T - 4)])
    if kind == "gym":
        return building(spec, door=(door, DOOR_WOOD), windows=[(8, ah - 64, WIN_SMALL), (aw - 40, ah - 64, WIN_SMALL)],
                        sign=("GYM", TINTS[spec["tint"]], 40))
    if kind == "fortress":
        return building(spec, door=(door, DOOR_WOOD) if door >= 0 else None,
                        windows=[(8, ah - 64, WIN_SMALL), (aw - 40, ah - 64, WIN_SMALL)], sign=("FORT", plain, 40))
    # Lodges: curtained windows beside the door, small windows upstairs.
    cols = [c for c in range(w) if c != door and (w <= 4 or 0 < c < w - 1)]
    wins = [(c * T, ah - 62, WIN_CURTAIN) for c in cols]
    if kind == "lodge" and w == 5:
        wins = [(x, ah - 62, WIN_CURTAIN) for x in (16, 64, 112)]
    if h - r + 1 >= 4:
        wins += [(c * T, ah - 62 - 2 * T, WIN_CURTAIN) for c in cols + ([door] if door >= 0 else [])]
    label = LABELS.get(kind)
    return building(spec, windows=wins, door=(door, DOOR_WOOD) if door >= 0 else None,
                    sign=(label, plain, 44) if label else None)


def towns(save):
    out = {}
    for town, specs in BUILDINGS.items():
        atlas = Image.new("RGBA", (sum(s["w"] for s in specs) * T, max(s["h"] for s in specs) * T + RISE * T))
        x = 0
        for spec in specs:
            atlas.alpha_composite(town_building(spec), (x, 0))
            x += spec["w"] * T
        save(atlas, f"town-{town}")
        out[int(town)] = atlas
    return out


# Battle backdrops: (ground terrain, far terrain, back-row props, framing props at the sides).
BATTLES = [
    ("Grass", "Water", ["bush", "tree-small", "bush-small", "bush", "tree-round", "bush-small"], ["palm-tall", "palm-tall2"]),
    ("Sand", "Water", [], ["palm", "palm2"]),
    ("Grass_Dark", "Water_Green", ["tree-tall", "cypress", "tree-round", "tree-oak", "cypress"], ["cattails", "reeds"]),
    ("Dirt_Tan", "Earth_Cracked", ["rock-big", "conifer", "saguaro", "boulder2", "conifer-slim"], ["rock-pile", "prickly-pear"]),
]


def battle_scenes(save, terrain_atlas, prop_atlas):
    import random
    from PIL import ImageDraw
    names = [p[0] for p in PROPS]

    def full(name, v=0):
        r = TERRAINS.index(name)
        return crop(terrain_atlas, (16 + v) * T, r * T, T, T)

    def edge(name, mask):
        r = TERRAINS.index(name)
        return crop(terrain_atlas, mask * T, r * T, T, T)

    def prop(name):
        i = names.index(name)
        cell = crop(prop_atlas, i % PROP_COLS * PROP_W, i // PROP_COLS * PROP_H, PROP_W, PROP_H)
        return cell

    for theme, (ground, far, back, front) in enumerate(BATTLES):
        rng = random.Random(77 + theme)
        im = Image.new("RGBA", (240, 140))
        for y in range(0, 140, T):
            for x in range(0, 240, T):
                im.alpha_composite(full(ground, rng.randrange(VARIANTS)), (x, y))
        # A band of the far terrain along the back, edged with proper transition tiles.
        for x in range(-16, 240, T):
            im.alpha_composite(full(far, rng.randrange(VARIANTS)), (x, -4))
            im.alpha_composite(edge(far, 3), (x, 28))
        for i in range(9 if back else 0):
            p = prop(back[i % len(back)])
            im.alpha_composite(p, (i * 30 - 64 + rng.randrange(-6, 7), 56 - PROP_H + 8 + rng.randrange(0, 8)))
        shade = Image.new("RGBA", im.size)
        d = ImageDraw.Draw(shade)
        for x, y, w in [(28, 116, 77), (139, 85, 79)]:
            d.ellipse((x, y, x + w, y + 14), (24, 40, 30, 90))
            d.ellipse((x + 4, y + 2, x + w - 4, y + 12), (255, 245, 200, 40))
        im.alpha_composite(shade)
        for i, (x, y) in enumerate([(2, 136), (238, 128)]):
            p = prop(front[i % len(front)])
            im.alpha_composite(p, (x - PROP_W // 2, y - PROP_H + 8))
        save(im, f"scene-{theme}")
