"""Rebuild Lowtide's assets: original monsters, icons and sounds plus prepared LPC artwork.

    generate.py OUT              build every runtime asset into OUT
    generate.py --draw-monsters  redraw the committed monster sprites in assets/monsters
"""
import math
import json
import random
import shutil
import struct
import sys
import wave
from pathlib import Path

from PIL import Image, ImageDraw

import credits
import favicon
import lpc
import motion
import rooms
from beasts import draw_beasts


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


def beasts():
    for i in range(10):
        im, d = art(64, 56)
        d.ellipse((7, 46, 57, 53), "#27374a62")
        if i == 0:  # Smog, gecko
            shape(d,"#bc644e",(6,32),(3,21),(9,24),(16,33),(28,33),(34,21),(46,16),(55,20),(60,28),(53,34),(41,35),(35,40),(35,46),(28,46),(29,38),(23,39),(19,46),(12,46),(15,39))
            d.line((8,28,15,35,27,36,36,27,45,21,53,22),"#f3a273",3)
            d.line((46,31,56,29),"#754858")
            for x,y in [(18,35),(26,35),(35,29),(39,25)]: d.point((x,y),"#ffe49f")
            eye=(49,24)
        elif i == 1:  # Skim, ray
            shape(d,"#388aaf",(4,42),(12,29),(28,18),(43,7),(43,20),(58,24),(61,31),(49,40),(29,42),(19,49),(9,49),(21,42))
            shape(d,"#67bfc7",(9,39),(20,28),(42,17),(39,27),(57,26),(51,33),(34,34),(25,40))
            d.line((33,40,47,37,56,33),"#aadfca",2)
            eye=(50,29)
        elif i == 2:  # Burr, quail
            shape(d,"#5b9765",(9,32),(6,25),(16,28),(22,18),(31,17),(36,12),(36,7),(44,9),(43,15),(49,18),(50,22),(57,25),(50,28),(48,38),(44,44),(40,47),(35,47),(37,43),(28,44),(25,48),(20,48),(21,43),(12,39))
            shape(d,"#9fb46b",(15,30),(23,25),(37,27),(36,34),(27,40),(18,37))
            d.line((29,24,36,17,44,17),"#d9dc94",3)
            d.line((50,23,55,25,50,26),"#f7b76b",2)
            eye=(45,21)
        elif i == 3:  # Rev, plated armadillo
            shape(d,"#ac573f",(4,43),(11,35),(12,25),(19,15),(31,12),(42,19),(45,27),(53,27),(60,36),(60,42),(51,43),(46,40),(45,47),(37,47),(36,42),(22,43),(20,48),(13,48),(15,39),(8,46))
            for x in (18,25,32): d.line((x,19-(x==25)*3,x+4,26,x+3,39),"#ed9765",3)
            d.line((15,26,19,19,29,15,38,19),"#ffbc78",2)
            eye=(51,34)
        elif i == 4:  # Wick, brush bird
            shape(d,"#df7451",(6,21),(15,26),(11,15),(22,24),(32,30),(39,24),(39,13),(42,10),(40,4),(47,7),(50,3),(50,10),(55,13),(61,17),(54,20),(51,32),(43,39),(38,40),(37,48),(31,49),(33,44),(32,38),(24,38),(15,31))
            shape(d,"#ad5052",(17,26),(28,29),(41,30),(36,36),(25,35))
            d.line((43,25,45,14,51,13),"#ffc181",3)
            eye=(51,15)
        elif i == 5:  # Gulp, pelican
            shape(d,"#5eabc0",(8,32),(15,34),(18,26),(28,22),(34,14),(33,8),(40,5),(47,8),(48,16),(60,26),(60,32),(52,38),(45,37),(42,44),(43,49),(34,49),(33,44),(25,43),(20,49),(14,49),(17,42),(12,38))
            shape(d,"#efb575",(44,19),(59,27),(58,32),(52,36),(45,34),(39,25))
            shape(d,"#86cfcd",(17,32),(25,25),(36,24),(35,35),(23,39))
            d.line((35,10,40,8,45,10),"#e0eac9",3)
            eye=(45,14)
        elif i == 6:  # Lock, gator
            shape(d,"#397f9a",(3,38),(6,30),(14,34),(20,27),(24,29),(29,24),(33,27),(38,20),(46,20),(49,25),(60,27),(61,38),(52,42),(45,41),(46,47),(38,47),(35,42),(23,41),(20,47),(13,47),(15,41))
            d.line((12,37,20,34,32,31,39,26,44,24),"#80c2be",3)
            d.line((41,36,58,34),"#d9e3b2",3)
            d.point((55,29),INK)
            eye=(44,26)
        elif i == 7:  # Sedge, reed snake
            shape(d,"#53966a",(6,43),(11,37),(10,32),(16,34),(18,39),(26,40),(31,36),(28,32),(28,24),(38,19),(39,11),(36,5),(42,7),(45,14),(47,6),(52,3),(50,15),(56,10),(56,17),(59,22),(58,28),(54,31),(43,31),(43,38),(47,41),(44,48),(18,50),(9,48))
            d.line((12,44,25,45,37,40,35,33,35,27,43,23,51,22),"#b9cd76",3)
            d.line((41,18,40,9),"#d8dc89")
            eye=(54,23)
        elif i == 8:  # Knap, garden tortoise
            shape(d,"#4f8766",(3,40),(10,33),(13,26),(20,20),(19,10),(24,15),(25,7),(29,11),(30,17),(34,13),(37,20),(46,24),(48,31),(55,28),(61,32),(61,40),(52,43),(47,42),(47,48),(39,48),(38,43),(23,44),(21,49),(13,49),(14,43))
            shape(d,"#8eaa6a",(12,35),(17,26),(27,20),(36,22),(44,29),(46,38),(21,41))
            d.line((16,33,26,25,36,27,43,34),"#d6cc85",2)
            d.line((24,26,27,34,24,39),"#557967")
            eye=(56,34)
        else:  # Pogo, jackrabbit
            shape(d,"#a48b91",(7,37),(12,32),(17,33),(20,26),(30,21),(34,18),(30,9),(30,3),(34,3),(40,15),(41,7),(45,3),(48,6),(47,19),(51,22),(53,27),(59,30),(57,35),(47,38),(40,36),(36,43),(42,47),(40,50),(28,50),(24,45),(14,45),(10,44))
            d.line((31,5,36,16),"#efb1a2",2)
            d.line((45,7,43,16),"#efb1a2",2)
            d.line((16,38,23,29,32,26),"#cfbda5",3)
            d.line((44,33,49,35,56,33),"#f3d9b2",2)
            eye=(48,27)
        x,y=eye
        d.rectangle((x-1,y-1,x+1,y+1),INK)
        d.point((x-1,y-1),"#fff0c7")
        save(im, f"beast-{i}")


def details():
    im,d=art(64,16)
    for i,color in enumerate(("#e2a36d","#7ccbc0")):
        x=i*16
        shape(d,color,(x+3,5),(x+7,2),(x+12,3),(x+14,6),(x+12,12),(x+7,14),(x+3,11))
        d.polygon([(x+5,6),(x+8,4),(x+11,5),(x+11,9),(x+8,11),(x+5,9)],"#516773")
        d.line((x+4,6,x+7,3,x+11,4),"#ffedb5")
    shape(d,"#ea9a7f",(37,3),(43,3),(43,6),(45,8),(45,13),(42,15),(37,15),(35,13),(35,8),(37,6))
    d.line((38,8,38,12),"#ffdfaa",2)
    d.line((37,2,43,2),"#f9d79c",2)
    shape(d,"#ffcf84",(56,0),(58,6),(63,4),(60,9),(63,14),(57,12),(54,15),(54,10),(49,8),(54,6))
    save(im,"details")


def audio():
    cues = {
        "select": [520, 760], "encounter": [180, 277, 413, 490],
        "attack": [320, 180], "damage": [145, 95], "capture": [340, 480, 610, 840],
        "level": [392, 523, 659, 784], "victory": [392, 392, 494, 587, 784],
        "faint": [240, 180, 95], "defeat": [440, 392, 329, 261, 196],
        "throw": [260, 440], "break": [660, 220, 310], "xp": [540, 625, 730],
    }
    for cue, pitches in cues.items():
        pcm = bytearray()
        for i, pitch in enumerate(pitches):
            n = 2800 if i == len(pitches)-1 else 1700
            for t in range(n):
                envelope = min(1,t/96) * (1-t/n)**1.5
                phase = (t*pitch/22050) % 1
                signal = (.68 if phase<.34 else -.38) + .25*math.sin(phase*math.tau)
                pcm.extend(struct.pack("<h", round(6500*envelope*signal)))
        with wave.open(str(ROOT / (cue+".wav")), "wb") as w:
            w.setparams((1,2,22050,0,"NONE","not compressed"))
            w.writeframes(pcm)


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

    im,d=art(90,10)
    for i, bg in enumerate(("#78bfad","#ebba82","#db9679","#c2a3cb","#90bfda",
                            "#e5cb9a","#a7c996","#fce09c","#a7df9b")):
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
        else:
            d.polygon([(x+2,2),(x+7,2),(x+7,5),(x+4,8),(x+2,5)],INK)
            d.point((x+4,4),bg)
    save(im,"atlas-icons")


if DRAW_MONSTERS:
    for old in MONSTERS.glob("beast-*.png"):
        old.unlink()
    beasts()
    draw_beasts(save, INK)
    sys.exit()

lpc.characters(save)
terrain_atlas = lpc.terrain(save)
prop_atlas = lpc.props(save)
lpc.decals(save)
lpc.ground(save)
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
audio()

if len(sys.argv)>2:
    roster = json.loads((Path(__file__).resolve().parents[2] / "internal/game/roster.json").read_text())
    names = ["Smog","Skim","Burr","Rev","Wick","Gulp","Lock","Sedge","Knap","Pogo"] + [row[1] for row in roster]
    sheet,d=art(800, 5*68, "#314554")
    for i, name in enumerate(names):
        im=Image.open(ROOT/f"beast-{i}.png").convert("RGBA")
        sheet.alpha_composite(im,((i%10)*80+8,(i//10)*68))
        d.text(((i%10)*80+9,(i//10)*68+53),name,fill="#f7dbab")
    sheet.save(sys.argv[2])
