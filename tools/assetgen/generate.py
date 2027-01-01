"""Rebuild Lowtide's assets: original icons and sounds plus prepared LPC artwork, and the
monster sprites from their pixel maps in pixels/.

    generate.py OUT              build every runtime asset into OUT
    generate.py --draw-monsters  redraw the committed monster sprites in assets/monsters
"""
import json
import shutil
import sys
from pathlib import Path

from PIL import Image, ImageDraw, ImageFilter

import credits
import favicon
import lpc
import motion
import pixels
import rooms
import sounds


# Monster sprites are committed so the game and MONSTERS.md share one copy.
MONSTERS = Path(__file__).resolve().parents[2] / "assets" / "monsters"
DRAW_MONSTERS = sys.argv[1] == "--draw-monsters"
ROOT = MONSTERS if DRAW_MONSTERS else Path(sys.argv[1])
ROOT.mkdir(parents=True, exist_ok=True)
INK = "#263345"


def art(w, h, color=None):
    im = Image.new("RGBA", (w, h), color)
    return im, ImageDraw.Draw(im)


def aerie():
    sheet, _ = art(16 * 32, 2 * 32)
    for mask in range(16):
        tile, d = art(32, 32, "#535d92")
        d.line((0, 29, 31, 29), fill="#596499")
        for side, (outer, inner) in enumerate((
            ((0, 0, 31, 1), (0, 3, 31, 3)),
            ((0, 0, 1, 31), (3, 0, 3, 31)),
            ((0, 30, 31, 31), (0, 28, 31, 28)),
            ((30, 0, 31, 31), (28, 0, 28, 31)),
        )):
            if not mask & (1 << side):
                d.rectangle(outer, fill="#293451")
                d.rectangle(inner, fill="#a5b2ed")
        sheet.alpha_composite(tile, (mask * 32, 0))
    crest, d = art(96, 64)
    d.ellipse((25, 8, 70, 53), outline="#c3cdf3", width=2)
    d.polygon([(47, 42), (22, 32), (9, 15), (30, 24), (43, 26),
               (48, 19), (54, 18), (60, 22), (54, 24), (52, 29),
               (68, 24), (86, 15), (73, 33), (56, 38), (52, 45)],
              fill="#f3d9a1", outline="#334064", width=2)
    sheet.alpha_composite(crest, (0, 32))
    save(sheet, "aerie")


def save(im, name):
    """Save a PNG, using an exact palette when the image has at most 256 colours."""
    im = im.convert("RGBA")
    clear = [(0, 0, 0, 0) if p[3] == 0 else p for p in lpc.pixels(im)]
    im.putdata(clear)
    colors = im.getcolors(256)
    if colors is not None:
        palette = [c for _, c in colors]
        index = {c: i for i, c in enumerate(palette)}
        out = Image.new("P", im.size)
        out.putpalette([v for c in palette for v in c[:3]])
        out.putdata([index[p] for p in clear])
        out.save(ROOT / (name + ".png"), optimize=True, transparency=bytes(c[3] for c in palette))
        return
    im.save(ROOT / (name + ".png"), optimize=True)


def shape(d, color, *points):
    d.polygon(points, fill=color, outline=INK)


def details():
    # One 16px icon per game.Items entry, in order, then the catch sparkle.
    im,d=art(96,16)
    for i,color in enumerate(("#e2a36d","#7ccbc0")):
        x=i*16
        shape(d,color,(x+3,5),(x+7,2),(x+12,3),(x+14,6),(x+12,12),(x+7,14),(x+3,11))
        d.polygon([(x+5,6),(x+8,4),(x+11,5),(x+11,9),(x+8,11),(x+5,9)],"#516773")
        d.line((x+4,6,x+7,3,x+11,4),"#ffedb5")
    def bottle(x,liquid,shine,cap):
        shape(d,liquid,(x+5,3),(x+11,3),(x+11,6),(x+13,8),(x+13,13),(x+10,15),(x+5,15),(x+3,13),(x+3,8),(x+5,6))
        d.line((x+6,8,x+6,12),shine,2)
        d.line((x+5,2,x+11,2),cap,2)
    bottle(32,"#ea9a7f","#ffdfaa","#f9d79c")
    # Buff Tonic: the Tonic's bottle filled with gold, a soft halo and two glints.
    glow,g=art(16,16)
    mask=Image.new("L",(16,16))
    ImageDraw.Draw(mask).polygon([(5,2),(11,2),(11,6),(13,8),(13,13),(10,15),(5,15),(3,13),(3,8),(5,6)],255)
    halo=mask.filter(ImageFilter.MaxFilter(3))
    g.bitmap((0,0),halo,"#fff2a880")
    im.alpha_composite(glow,(48,0))
    bottle(48,"#f2c13d","#fff6c2","#fff0b8")
    for x,y in ((49,3),(62,5)):
        d.point((x,y),"#ffffff")
    # Cordial: a round flask of rose cordial with a cork and a white heart, for reviving.
    x=64
    d.ellipse((x+2,5,x+14,16),"#d9506e",INK)
    d.rectangle((x+6,2,x+10,6),"#d9506e",INK)
    d.line((x+7,6,x+9,6),"#d9506e")
    d.rectangle((x+6,0,x+10,2),"#b98353",INK)
    for px,py in ((x+6,9),(x+7,9),(x+9,9),(x+10,9),(x+5,10),(x+6,10),(x+7,10),(x+8,10),(x+9,10),(x+10,10),(x+11,10),
                  (x+6,11),(x+7,11),(x+8,11),(x+9,11),(x+10,11),(x+7,12),(x+8,12),(x+9,12),(x+8,13)):
        d.point((px,py),"#fff3f2")
    d.line((x+4,9,x+4,12),"#f59bb0")
    shape(d,"#ffcf84",(88,0),(90,6),(95,4),(92,9),(95,14),(89,12),(86,15),(86,10),(81,8),(86,6))
    save(im,"details")


def atlas():
    # Region art for the Pocket Atlas; keep its size in step with game.AtlasW x AtlasH.
    im, d = art(224, 208, "#498e99")
    coast = [(16,0),(212,0),(206,34),(198,58),(200,84),(194,104),(198,124),(190,142),
             (168,152),(156,170),(142,188),(124,198),(96,200),(74,192),(52,186),
             (28,180),(18,160),(22,132),(14,104),(20,72),(12,40)]
    d.polygon(coast, "#e7c995", "#324956")
    d.polygon([(x+(4 if x<112 else -4), y+(4 if y<100 else -5)) for x, y in coast], "#91b887")
    # Northwestern desert around Mesa Vista and Red Grade.
    d.polygon([(22,44),(64,38),(78,56),(72,84),(64,112),(42,120),(26,110),(24,76)], "#c19577")
    # Eastern wetlands from Sawgrass up the Cypress Trail.
    d.polygon([(132,122),(150,112),(166,88),(188,84),(192,104),(190,136),(172,146),(150,144),(134,140)], "#6e9a80")
    for x,y in [(160,120),(182,96),(174,132),(146,134),(184,116)]:
        d.line((x-5,y,x+4,y,x+8,y+3,x+4,y+5,x-8,y+5), "#4d8290", 2)
    # High sierra across the north, with Lake Tahoe below the peaks.
    for x,y in [(22,12),(44,20),(66,10),(84,26),(94,10),(162,34),(156,12),(176,22),(196,10),(78,44),(150,48)]:
        shape(d,"#a87a67",(x-8,y+7),(x,y-7),(x+9,y+7))
        d.line((x-3,y,x,y-6,x+3,y),"#f3d9a8")
    d.ellipse((120,8,148,30), "#5fa3b3", "#324956")
    d.line((126,18,134,18),"#8fcbbe")
    # Pine forest on the foothills.
    for x,y in [(96,58),(128,60),(98,90),(126,92),(94,112),(130,112),(150,62),(84,74)]:
        d.polygon([(x-3,y+3),(x,y-4),(x+4,y+3)], "#5d8c6f")
        d.line((x,y+3,x,y+5),"#7e725e")
    # The keys of the Overseas Road and the hidden cove.
    for x,y,w in [(170,160,8),(178,172,7),(188,182,9),(198,192,10)]:
        d.ellipse((x-w,y-3,x+w,y+3), "#e7c995", "#324956")
    for x,y in [(4,190),(40,196),(70,204),(150,202),(206,150),(212,112),(210,60),(4,120),(6,70)]:
        d.line((x,y,x+10,y), "#8fcbbe")
        d.line((x+4,y+4,x+14,y+4), "#67adb2")
    save(im,"atlas")

    im,d=art(100,10)
    for i, bg in enumerate(("#78bfad","#ebba82","#db9679","#c2a3cb","#90bfda",
                            "#e5cb9a","#a7c996","#fce09c","#a7df9b","#f2f4f6")):
        x=i*10
        d.rectangle((x,0,x+9,9), bg, INK)
        if i==0:
            d.rectangle((x+4,2,x+5,7),INK)
            d.rectangle((x+2,4,x+7,5),INK)
        elif i==1:
            d.rectangle((x+2,4,x+7,7),INK)
            d.arc((x+3,2,x+6,5),180,360,INK)
        elif i in (2,8):
            d.polygon([(x+5,1),(x+8,4),(x+7,7),(x+5,8),(x+2,6),(x+2,4)],outline=INK)
            if i==8: d.line((x+3,5,x+4,6,x+7,3),INK)
        elif i==3:
            d.line((x+2,2,x+7,7),INK,2)
            d.line((x+7,2,x+2,7),INK,2)
        elif i==4:
            d.line((x+2,4,x+7,4,x+5,2),INK)
            d.line((x+7,4,x+5,6),INK)
        elif i==5:
            d.rectangle((x+3,2,x+6,7),None,INK)
            d.point((x+5,5),INK)
        elif i==6:
            d.rectangle((x+4,2,x+5,3),INK)
            d.rectangle((x+4,5,x+5,7),INK)
        elif i==7:
            d.polygon([(x+2,2),(x+7,2),(x+7,5),(x+4,8),(x+2,5)],INK)
            d.point((x+4,4),bg)
        else:
            # Another rider: a head and shoulders.
            d.rectangle((x+4,2,x+5,3),INK)
            d.rectangle((x+3,5,x+6,5),INK)
            d.rectangle((x+2,6,x+7,7),INK)
    save(im,"atlas-icons")


if DRAW_MONSTERS:
    for old in MONSTERS.glob("beast-*.png"):
        old.unlink()
    pixels.draw(save, "#27374a62")
    sys.exit()

lpc.characters(save)
terrain_atlas = lpc.terrain(save)
prop_atlas = lpc.props(save)
lpc.decals(save)
lpc.ground(save, terrain_atlas)
rooms.rooms(save)
lpc.fences(save)
aerie()
lpc.water(save)
lpc.towns(save)
motion.doors(save)
motion.sway(save, prop_atlas)
motion.shore(save, terrain_atlas)
lpc.battle_scenes(save, terrain_atlas, prop_atlas)
(ROOT.parent / "credits.html").write_text(credits.page())
favicon.write(ROOT.parent)
for sprite in sorted(MONSTERS.glob("beast-*.png")):
    shutil.copyfile(sprite, ROOT / sprite.name)
# The type emblems docgen draws, for the /docs page.
for emblem in sorted((MONSTERS.parent / "emblems").glob("*.png")):
    shutil.copyfile(emblem, ROOT / f"emblem-{emblem.name}")
details()
atlas()
sounds.build(ROOT)

if len(sys.argv)>2:
    roster = json.loads((Path(__file__).resolve().parents[2] / "internal/game/roster.json").read_text())
    names = ["Smog","Skim","Burr","Rev","Wick","Gulp","Lock","Sedge","Knap","Pogo"] + [row[1] for row in roster]
    sheet,d=art(800, 5*68, "#314554")
    for i, name in enumerate(names):
        im=Image.open(ROOT/f"beast-{i}.png").convert("RGBA")
        sheet.alpha_composite(im,((i%10)*80+8,(i//10)*68))
        d.text(((i%10)*80+9,(i//10)*68+53),name,fill="#f7dbab")
    sheet.save(sys.argv[2])
