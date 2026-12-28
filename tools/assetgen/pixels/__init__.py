"""Monsters as hand-placed pixel art: one character per pixel, facing right.

Each module holds SPRITES = {species id: (palette, art)}. A map is 64x56 rows of palette
keys, "." for transparent, with hue-shifted ramps per material, a dark outline tinted to
the material and light from the top left, to match the LPC characters and scenery. The
ground shadow is drawn underneath like every other monster.
"""

import importlib
import pkgutil

from PIL import Image, ImageColor, ImageDraw


def sprites():
    found = {}
    for m in sorted(pkgutil.iter_modules(__path__), key=lambda m: m.name):
        for i, art in importlib.import_module(f"{__name__}.{m.name}").SPRITES.items():
            assert i not in found, f"species {i} is drawn twice"
            found[i] = art
    return found


def render(palette, art, shadow):
    rows = art.strip("\n").split("\n")
    assert len(rows) == 56 and all(len(r) == 64 for r in rows), "maps are 64x56"
    im = Image.new("RGBA", (64, 56))
    ImageDraw.Draw(im).ellipse((7, 46, 57, 53), shadow)
    px = im.load()
    for y, row in enumerate(rows):
        for x, ch in enumerate(row):
            if ch != ".":
                px[x, y] = ImageColor.getrgb(palette[ch]) + (255,)
    return im


def draw(save, shadow):
    """Draws every species with a pixel map, replacing any older drawing of it."""
    for i, (palette, art) in sorted(sprites().items()):
        save(render(palette, art, shadow), f"beast-{i}")
