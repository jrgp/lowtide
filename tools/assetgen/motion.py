"""Small animation frames for the overworld, derived from Lowtide's prepared LPC sheets.

doors.png    each enterable door closed, ajar and open, the size and place of the piece baked
             into the town sheets, so a frame drawn over the building swaps the door.
sway.png     tall grass that parts and shakes as someone walks through it, and reeds, cattails
             and potted flowers whose tops lean a pixel or two in the breeze.
shore.png    foam lapping every land terrain's water edge, by corner mask, and a ripple ring.

internal/scenery indexes these sheets with the same constants.
"""
from PIL import Image, ImageFilter

import lpc

T = lpc.T
# A door frame is the trimmed DOOR_WOOD/DOOR_OPEN piece: 32x52.
DOOR_W, DOOR_H = 32, 52
# Motion cells crop the middle of a prop cell: 48 wide, the bottom 80 rows, foot 8 above the bottom.
CELL_W, CELL_H = 48, 80
CELL_X, CELL_Y = (lpc.PROP_W - CELL_W) // 2, lpc.PROP_H - CELL_H
# (prop name, frames): tall grass rustles in four frames, the rest sway in two.
MOTION = [("tall-grass", 4), ("tall-grass2", 4), ("cattails", 2), ("cattails2", 2), ("reeds", 2),
          ("pot-flowers", 2), ("pot-flowers2", 2)]
SHORE_FRAMES = 4


def doors(save):
    parts = lpc.parts_sheet()
    closed, opened = lpc.trim(parts, lpc.DOOR_WOOD), lpc.trim(parts, lpc.DOOR_OPEN)
    assert closed.size == opened.size == (DOOR_W, DOOR_H)
    assert all(b[3] == 255 for a, b in zip(lpc.pixels(closed), lpc.pixels(opened)) if a[3]), "open must cover closed"
    # The leaf hinges on the left (its knob is on the right); ajar, it swings in and narrows.
    leaf = closed.crop((5, 3, 27, 47)).resize((10, 44), Image.NEAREST)
    leaf.putdata([(r * 3 // 4, g * 3 // 4, b * 3 // 4, a) for r, g, b, a in lpc.pixels(leaf)])
    ajar = opened.copy()
    ajar.alpha_composite(leaf, (5, 3))
    out = Image.new("RGBA", (3 * DOOR_W, DOOR_H))
    for i, im in enumerate((closed, ajar, opened)):
        out.alpha_composite(im, (i * DOOR_W, 0))
    save(out, "doors")
    return out


def shear(im, shift):
    """Shift each row of im sideways by shift(row height above the art's base, 0..1, column)."""
    box = im.getbbox()
    if not box:
        return im.copy()
    top, base = box[1], box[3] - 1
    out = Image.new("RGBA", im.size)
    src = im.load()
    dst = out.load()
    for y in range(im.height):
        t = (base - y) / max(1, base - top)
        for x in range(im.width):
            p = src[x, y]
            if p[3] == 0:
                continue
            nx = x + shift(max(0.0, t), x)
            if 0 <= nx < im.width and dst[nx, y][3] == 0:
                dst[nx, y] = p
    return out


def sway(save, prop_atlas):
    names = [p[0] for p in lpc.PROPS]
    out = Image.new("RGBA", (4 * CELL_W, len(MOTION) * CELL_H))
    for row, (name, frames) in enumerate(MOTION):
        i = names.index(name)
        x0 = i % lpc.PROP_COLS * lpc.PROP_W + CELL_X
        y0 = i // lpc.PROP_COLS * lpc.PROP_H + CELL_Y
        rest = prop_atlas.crop((x0, y0, x0 + CELL_W, y0 + CELL_H))
        whole = prop_atlas.crop((x0 - CELL_X, y0 - CELL_Y, x0 - CELL_X + lpc.PROP_W, y0 + CELL_H))
        opaque = lambda im: sum(1 for p in lpc.pixels(im) if p[3])
        assert opaque(rest) and opaque(rest) == opaque(whole), f"{name} must fit a motion cell"
        mid = (rest.getbbox()[0] + rest.getbbox()[2]) / 2
        if frames == 4:
            # Blades part outward from the middle, then shake right and left as they settle.
            seq = [rest,
                   shear(rest, lambda t, x: round(2.2 * t * (1 if x >= mid else -1))),
                   shear(rest, lambda t, _: round(2 * t * t)),
                   shear(rest, lambda t, _: -round(1.4 * t * t))]
        else:
            seq = [rest, shear(rest, lambda t, _: round(1.6 * t * t))]
        for f, im in enumerate(seq):
            out.alpha_composite(im, (f * CELL_W, row * CELL_H))
    save(out, "sway")
    return out


def shore(save, terrain_atlas):
    """Foam on the water side of each land terrain's shoreline tiles, then a ripple row.

    Rows follow terrain.png; columns are mask * SHORE_FRAMES + frame. The foam keeps a faint line
    against the shore and a brighter, dithered wave that runs up the beach and back.
    """
    rows = terrain_atlas.height // T
    out = Image.new("RGBA", (16 * SHORE_FRAMES * T, (rows + 1) * T))
    for row in range(rows):
        for mask in range(1, 15):
            tile = terrain_atlas.crop((mask * T, row * T, mask * T + T, row * T + T))
            land = tile.getchannel("A").point(lambda a: 255 if a >= 128 else 0)
            # Close pinholes in the land and drop stray specks so the foam follows the coast.
            land = land.filter(ImageFilter.MaxFilter(3)).filter(ImageFilter.MinFilter(3))
            land = land.filter(ImageFilter.MinFilter(3)).filter(ImageFilter.MaxFilter(3))
            if not land.getbbox():
                continue
            grown = [land]
            for _ in range(4):
                grown.append(grown[-1].filter(ImageFilter.MaxFilter(3)))
            water = tile.getchannel("A")
            near = [[grown[k].getpixel((x, y)) and not grown[k - 1].getpixel((x, y)) and water.getpixel((x, y)) < 128
                     for x in range(T) for y in range(T)] for k in range(1, 5)]
            for f, (wave, alpha) in enumerate(((2, 96), (3, 84), (4, 60), (3, 84))):
                im = Image.new("RGBA", (T, T))
                for k, a in ((1, 104), (wave, alpha)):
                    for i, on in enumerate(near[k - 1]):
                        x, y = i // T, i % T
                        if on and (k < 4 or (x + y) % 2):
                            im.putpixel((x, y), (236, 248, 255, a))
                out.paste(im, ((mask * SHORE_FRAMES + f) * T, row * T))
    # Ripples: a ring that widens and fades over four frames.
    for f in range(SHORE_FRAMES):
        im = Image.new("RGBA", (T, T))
        rx, ry, alpha = 3 + 3 * f, 1.5 + 1.5 * f, 150 - 30 * f
        for x in range(T):
            for y in range(T):
                d = ((x - 15.5) / rx) ** 2 + ((y - 15.5) / ry) ** 2
                if abs(d - 1) < 0.9 / max(rx, ry) * 2 and (x + f) % 4 != 0:
                    im.putpixel((x, y), (236, 248, 255, alpha))
        out.paste(im, (f * T, rows * T))
    save(out, "shore")
    return out
