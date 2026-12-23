"""Draw Lowtide's favicon: the wordmark's gold L on an interface panel above low water.

Writes favicon.ico (16, 32 and 48 px), icon-192.png and apple-touch-icon.png into a
directory. Every size is the same 16x16 pixel drawing scaled by whole numbers, so it stays
as crisp as the game.
"""
from pathlib import Path

from PIL import Image

# The game's interface colors (internal/client/ui.go) and its water element colors.
COLORS = {
    ".": (0, 0, 0, 0),
    "R": (87, 128, 119, 255),   # rim
    "D": (23, 41, 50, 255),     # deep panel
    "G": (245, 188, 121, 255),  # gold
    "F": (255, 236, 208, 255),  # wave crest
    "W": (123, 197, 216, 255),  # water
    "T": (56, 138, 175, 255),   # deep water
}

ICON = """
..RRRRRRRRRRRR..
.RDDDDDDDDDDDDR.
RDDDDDDDDDDDDDDR
RDDDGGDDDDDDDDDR
RDDDGGDDDDDDDDDR
RDDDGGDDDDDDDDDR
RDDDGGDDDDDDDDDR
RDDDGGDDDDDDDDDR
RDDDGGDDDDDDDDDR
RDDDGGGGGGGGDDDR
RDDDGGGGGGGGDDDR
RDDDDDDDDDDDDDDR
RDDFFDDDFFDDDFFR
RFWWWFFFWWWFFFWR
.RTTTTTTTTTTTTR.
..RRRRRRRRRRRR..
"""


def drawing():
    rows = ICON.strip().splitlines()
    assert len(rows) == 16 and all(len(r) == 16 for r in rows), "the favicon is 16x16"
    img = Image.new("RGBA", (16, 16))
    img.putdata([COLORS[c] for row in rows for c in row])
    return img


def scaled(img, k):
    return img.resize((img.width * k, img.height * k), Image.Resampling.NEAREST)


def write(out: Path):
    icon = drawing()
    sizes = [scaled(icon, k) for k in (1, 2, 3)]
    sizes[-1].save(out / "favicon.ico", sizes=[s.size for s in sizes], append_images=sizes[:-1])
    scaled(icon, 12).save(out / "icon-192.png", optimize=True)
    # iOS draws touch icons on black and rounds the corners itself, so fill the panel color.
    touch = Image.new("RGBA", (180, 180), COLORS["D"])
    big = scaled(icon, 11)
    touch.alpha_composite(big, ((180 - big.width) // 2, (180 - big.height) // 2))
    touch.convert("RGB").save(out / "apple-touch-icon.png", optimize=True)


if __name__ == "__main__":
    import sys
    write(Path(sys.argv[1]))
