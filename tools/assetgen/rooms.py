"""rooms.png: the floors, walls and furniture of the town clinics and shops.

Each room style is one ROW_H-tall row, indexed by internal/game Map.Room - 1 (the interiors'
map order). Columns are 32px wide; floors and walls fill the top 32px of their cell and
furniture stands on the cell's bottom edge, so internal/scenery anchors a piece on the bottom
of its tile:

    0 floor   1 back wall   2-4 counter left, middle, right   5-6 shelves   7 healing machine
    8 bed (two tiles tall)

Everything is cut from the vendored LPC floors, walls, containers and medieval decorations
packs, with the counters, shelves and beds assembled from their planks, cloth and wares.
"""
from PIL import Image, ImageDraw

import lpc

T = lpc.T
ROW_H = 2 * T
COLS = 9
FLOORS = "lpc-floors/floors.png"
BOX = lpc.BOX
MED = lpc.MED

# Counter tops and fronts, as (column, row) tiles of floors.png.
WOOD_LIGHT, WOOD_MID, WOOD_DARK, WOOD_RED = (6, 37), (2, 39), (6, 43), (4, 41)
DRIFTWOOD, MARBLE, COQUINA, SLATE = (6, 35), (14, 51), (14, 53), (12, 61)
# Cloth rolls in the medieval decorations, by colour: blue, red, green, tan.
CLOTH = {"blue": 1184, "red": 1216, "green": 1248, "tan": 1280}
# Wares on the shelves: (sheet, box) of small pieces trimmed from the containers pack.
POTIONS = [(BOX, (36, 1472, 60, 1504)), (BOX, (68, 1472, 92, 1504)), (BOX, (196, 1472, 220, 1504)),
           (BOX, (132, 1440, 156, 1472)), (BOX, (260, 1440, 284, 1472)), (BOX, (324, 1472, 348, 1504))]
GOODS = [(BOX, (4, 1376, 28, 1408)), (BOX, (68, 1376, 92, 1408)), (BOX, (132, 1376, 156, 1408)),
         (BOX, (0, 1152, 32, 1184)), (BOX, (64, 1152, 96, 1184)), (BOX, (352, 1376, 380, 1408)),
         (BOX, (0, 1216, 32, 1248)), (BOX, (130, 1216, 160, 1248))]
# The healing machine: a white metal chest with its lid open over a closed one.
CHEST_SHUT, CHEST_OPEN = (96, 353, 32, 31), (96, 385, 32, 31)
ORB = (BOX, (452, 1536, 476, 1568))

# Room styles in map order (28 onwards): floor tile, back wall material (lpc.WALLS), counter
# top and front, shelf wares and the beds' blanket. Each town keeps its exterior's material
# and climate: Tahoe logs, Mesa Vista adobe and saltillo tile, St. Augustine
# coquina stone, Key Largo pastel plaster and driftwood.
ROOMS = [
    # Del Mar
    {"floor": (3, 51), "wall": "cream", "top": MARBLE, "front": WOOD_LIGHT, "wares": "potions", "blanket": "blue"},
    {"floor": (0, 37), "wall": "yellow", "top": WOOD_LIGHT, "front": WOOD_MID, "wares": "goods"},
    # Key Largo
    {"floor": (14, 51), "wall": "plaster", "top": MARBLE, "front": DRIFTWOOD, "wares": "potions", "blanket": "blue"},
    {"floor": DRIFTWOOD, "wall": "yellow", "top": DRIFTWOOD, "front": WOOD_LIGHT, "wares": "goods"},
    # Palmetto
    {"floor": (4, 51), "wall": "cream", "top": MARBLE, "front": WOOD_MID, "wares": "potions", "blanket": "green"},
    {"floor": (2, 47), "wall": "green", "top": WOOD_MID, "front": WOOD_DARK, "wares": "goods"},
    # Mesa Vista
    {"floor": (16, 37), "wall": "stucco", "top": WOOD_LIGHT, "front": WOOD_RED, "wares": "potions", "blanket": "red"},
    {"floor": (2, 45), "wall": "adobe", "top": WOOD_RED, "front": WOOD_DARK, "wares": "goods"},
    # Carmel
    {"floor": MARBLE, "wall": "cream", "top": WOOD_MID, "front": WOOD_LIGHT, "wares": "potions", "blanket": "tan"},
    {"floor": (12, 39), "wall": "blue", "top": WOOD_LIGHT, "front": WOOD_DARK, "wares": "goods"},
    # Sierra Vista
    {"floor": SLATE, "wall": "plaster", "top": MARBLE, "front": SLATE, "wares": "potions", "blanket": "blue"},
    {"floor": WOOD_MID, "wall": "stone", "top": SLATE, "front": WOOD_DARK, "wares": "goods"},
    # St. Augustine
    {"floor": COQUINA, "wall": "stucco", "top": COQUINA, "front": WOOD_RED, "wares": "potions", "blanket": "red"},
    {"floor": (24, 62), "wall": "stone", "top": COQUINA, "front": WOOD_DARK, "wares": "goods"},
    # Tahoe
    {"floor": WOOD_DARK, "wall": "logs", "top": WOOD_MID, "front": WOOD_DARK, "wares": "potions", "blanket": "red"},
    {"floor": WOOD_RED, "wall": "logs", "top": WOOD_LIGHT, "front": WOOD_DARK, "wares": "goods"},
]

OUTLINE = (40, 28, 22, 255)


def tile(at):
    return lpc.crop(lpc.sheet(FLOORS), at[0] * T, at[1] * T, T, T)


def tint(im, f):
    out = im.copy()
    out.putdata([(min(255, int(r * f)), min(255, int(g * f)), min(255, int(b * f)), a) for r, g, b, a in lpc.pixels(im)])
    return out


def wall(material):
    path, wx, wy, span = lpc.WALLS[material]
    return lpc.crop(lpc.sheet(path), (wx + 1) * T, (wy + 1) * T, T, T)


def counter(style, end):
    """One 32px counter segment, 46px tall: a worktop over a panelled front. end is -1 for the
    left end, 1 for the right and 0 between them."""
    h, lip = 46, 14
    im = Image.new("RGBA", (T, h))
    im.alpha_composite(tint(tile(style["top"]), 1.08).crop((0, 0, T, lip)), (0, 0))
    front = tint(tile(style["front"]), 0.86)
    im.alpha_composite(front.crop((0, 0, T, h - lip - 2)), (0, lip))
    d = ImageDraw.Draw(im)
    d.line((0, 0, T - 1, 0), fill=OUTLINE)
    d.line((0, lip - 1, T - 1, lip - 1), fill=(255, 255, 255, 70))
    d.line((0, lip, T - 1, lip), fill=OUTLINE)
    d.line((0, lip + 1, T - 1, lip + 1), fill=(0, 0, 0, 60))
    d.rectangle((0, h - 2, T - 1, h - 1), fill=(24, 18, 14, 150))
    # Panels on the front, one per segment.
    d.rectangle((5, lip + 6, T - 6, h - 8), outline=(0, 0, 0, 55))
    d.line((6, lip + 7, T - 7, lip + 7), fill=(255, 255, 255, 40))
    if end < 0:
        d.line((0, 0, 0, h - 3), fill=OUTLINE)
    if end > 0:
        d.line((T - 1, 0, T - 1, h - 3), fill=OUTLINE)
    return im


def shelf(style, k):
    """A standing shelf two tiles tall, stocked with potions in clinics or wares in shops."""
    im = Image.new("RGBA", (T, ROW_H - 2))
    frame = tint(tile(style["front"]), 0.95)
    im.alpha_composite(frame, (0, 0))
    im.alpha_composite(frame, (0, T))
    d = ImageDraw.Draw(im)
    d.rectangle((3, 4, T - 4, im.height - 4), fill=(44, 32, 26, 255))
    wares = POTIONS if style["wares"] == "potions" else GOODS
    boards = [4 + 19, 4 + 38, im.height - 4]
    for row, y in enumerate(boards):
        d.rectangle((2, y - 1, T - 3, y + 1), fill=(118, 84, 54, 255))
        d.line((2, y - 1, T - 3, y - 1), fill=(160, 120, 80, 255))
        x = 4
        for j in range(2):
            path, box = wares[(k * 3 + row * 2 + j) % len(wares)]
            piece = lpc.trim(lpc.sheet(path), box)
            piece = piece.resize((max(1, piece.width * 15 // max(15, piece.height)), min(15, piece.height)), Image.NEAREST)
            if x + piece.width > T - 4:
                break
            im.alpha_composite(piece, (x, y - 1 - piece.height))
            x += piece.width + 1
    d.rectangle((0, 0, T - 1, im.height - 1), outline=OUTLINE)
    return im


def machine():
    """The clinic's healing machine: a white cabinet with a glowing tray of restoring orbs."""
    box = lpc.sheet(BOX)
    im = Image.new("RGBA", (T, 56))
    im.alpha_composite(lpc.crop(box, *CHEST_SHUT), (0, 56 - 31))
    im.alpha_composite(lpc.crop(box, *CHEST_OPEN), (0, 56 - 31 - 22))
    orb = lpc.trim(lpc.sheet(ORB[0]), ORB[1])
    orb = orb.resize((orb.width * 9 // orb.height, 9), Image.NEAREST)
    for i, x in enumerate((4, 12, 20)):
        im.alpha_composite(orb, (x + (8 - orb.width) // 2, 56 - 31 - 22 + 5))
    d = ImageDraw.Draw(im)
    # A pink cross on the cabinet's front marks it as the clinic's.
    cx, cy = T // 2, 56 - 12
    d.rectangle((cx - 1, cy - 4, cx, cy + 3), fill=(232, 96, 128, 255))
    d.rectangle((cx - 4, cy - 1, cx + 3, cy), fill=(232, 96, 128, 255))
    return im


def bed(style):
    """A single bed seen from above, head against the wall: wooden frame, pillow and blanket."""
    im = Image.new("RGBA", (T, ROW_H))
    frame = tint(tile(WOOD_MID), 0.8)
    im.alpha_composite(frame.crop((0, 0, T, 10)), (0, 0))
    d = ImageDraw.Draw(im)
    d.rectangle((1, 6, T - 2, ROW_H - 3), fill=(236, 236, 240, 255), outline=OUTLINE)
    d.rounded_rectangle((5, 10, T - 6, 20), radius=3, fill=(250, 250, 252, 255), outline=(170, 174, 190, 255))
    cloth = lpc.crop(lpc.sheet(MED), 208, CLOTH[style.get("blanket", "blue")], T - 4, 30)
    cloth = cloth.resize((T - 4, ROW_H - 30), Image.NEAREST)
    im.alpha_composite(cloth, (2, 25))
    d.line((2, 25, T - 3, 25), fill=(255, 255, 255, 120))
    d.rectangle((0, 0, T - 1, 9), outline=OUTLINE)
    d.rectangle((1, ROW_H - 3, T - 2, ROW_H - 1), fill=(24, 18, 14, 140))
    return im


def rooms(save):
    atlas = Image.new("RGBA", (COLS * T, len(ROOMS) * ROW_H))
    for row, style in enumerate(ROOMS):
        y = row * ROW_H

        def put(col, im):
            atlas.alpha_composite(im, (col * T, y + ROW_H - im.height))

        atlas.alpha_composite(tile(style["floor"]), (0, y))
        atlas.alpha_composite(wall(style["wall"]), (T, y))
        for i, end in enumerate((-1, 0, 1)):
            put(2 + i, counter(style, end))
        put(5, shelf(style, 0))
        put(6, shelf(style, 1))
        put(7, machine())
        put(8, bed(style))
    save(atlas, "rooms")
    return atlas
