"""Rebuild Lowtide's original pixel art and PCM sound effects."""
import math
import random
import struct
import sys
import wave
from pathlib import Path

from PIL import Image, ImageDraw


ROOT = Path(sys.argv[1])
ROOT.mkdir(parents=True, exist_ok=True)
INK = "#263345"


def art(w, h, color=None):
    im = Image.new("RGBA", (w, h), color)
    return im, ImageDraw.Draw(im)


def save(im, name):
    im.save(ROOT / (name + ".png"), optimize=True)


def shape(d, color, *points):
    d.polygon(points, fill=color, outline=INK)


THEMES = [
    ("#83bb81", "#a4cd94", "#678592", "#ffd9a1", "#45aab1", "#ed8d65"),
    ("#9ec68c", "#b9d597", "#82818c", "#ffe4ab", "#37b8c0", "#ce8769"),
    ("#76ba9e", "#97d8ad", "#617e8e", "#ffe2aa", "#3da8c5", "#58a4af"),
    ("#79a876", "#92ba80", "#777d7a", "#c5bd87", "#4b9390", "#9d795c"),
    ("#70ae80", "#95c28e", "#718388", "#e7d49a", "#3c9b9b", "#6ca86d"),
    ("#b9a875", "#cfb880", "#8d7f79", "#e8c28e", "#6395a8", "#bd7259"),
    ("#c1aa7a", "#d9ba84", "#8c7c78", "#f0ca9a", "#6596aa", "#ca765c"),
]


def tiles():
    atlas, _ = art(336, 112)
    for row, (grass, light, road, sand, water, roof) in enumerate(THEMES):
        rng = random.Random(12 + row)
        for tile in range(21):
            tile_im, d = art(16, 16, grass)
            for _ in range(12):
                x, y = rng.randrange(16), rng.randrange(16)
                d.point((x, y), fill=light)
            if tile in (1, 20):
                d.rectangle((0, 0, 15, 15), road)
                if tile == 1:
                    d.line((0, 1, 15, 1), "#566676")
                    d.line((2, 15, 10, 15), "#e8c98a")
                else:
                    d.line((0, 14, 15, 14), "#566676")
                    d.line((2, 0, 10, 0), "#e8c98a")
                d.point((10, 5), "#a7adb0")
            elif tile == 2:
                d.rectangle((0, 0, 15, 15), sand)
                for x, y in [(2, 4), (9, 3), (14, 9), (3, 13)]:
                    d.line((x, y, x + 1, y), "#d8b786")
            elif tile == 3:
                d.rectangle((0, 0, 15, 15), water)
                for x, y in [(1, 4), (9, 9), (2, 14)]:
                    d.line((x, y, x + 4, y), "#a1ddcf")
                    d.point((x + 5, y - 1), "#d1f6df")
            elif tile == 4:
                d.rectangle((0, 0, 15, 15), "#64996c")
                for x, y in [(2, 6), (9, 7), (6, 14), (13, 14)]:
                    d.line((x - 2, y - 4, x, y, x + 3, y - 5), "#365f55", 2)
                    d.line((x, y, x + 1, y - 4), "#bbe09b")
            elif tile in (5, 6):
                d.ellipse((2, 11, 15, 15), "#629471")
                d.line((7, 14, 8, 6), "#704f47", 3)
                if tile == 5:
                    shape(d, "#397c64", (0, 7), (2, 3), (6, 2), (8, 4), (11, 1), (15, 3), (15, 7), (11, 5), (15, 11), (11, 10), (8, 7), (4, 12), (4, 7))
                    d.line((2, 5, 6, 4, 8, 5, 12, 3, 14, 4), "#8fcb83")
                else:
                    shape(d, "#407b61", (8, 0), (12, 6), (10, 6), (15, 12), (1, 12), (5, 6), (3, 6))
                    d.line((8, 2, 5, 7, 7, 7, 4, 10), "#88ad77")
            elif tile == 7:
                for y in (6, 11):
                    d.line((0, y, 15, y), "#7c655a", 3)
                    d.line((0, y - 1, 15, y - 1), "#e6c6a0")
                d.polygon([(5, 14), (5, 4), (7, 2), (9, 4), (9, 14)], "#b88e68", INK)
            elif tile == 8:
                d.rectangle((0, 0, 15, 15), roof)
                for y in (3, 8, 13):
                    d.line((0, y, 15, y), "#795b59")
                    d.line((2+(y % 3)*3, y-2, 2+(y % 3)*3, y), "#795b59")
                d.point((4, 1), "#f2bc93")
            elif tile in (9, 10):
                d.rectangle((0, 0, 15, 15), "#f1d5a5")
                d.line((0, 0, 15, 0), "#876c69", 2)
                d.line((0, 15, 15, 15), "#ba9275")
                if tile == 9:
                    d.rectangle((3, 4, 12, 11), "#557b86", INK)
                    d.line((4, 5, 10, 5, 6, 9), "#add8ce")
                    d.line((8, 5, 8, 10), "#f8e6bf")
                else:
                    d.rectangle((3, 2, 12, 15), "#4d756f", INK)
                    d.rectangle((5, 4, 10, 8), "#aad7bd", "#729387")
                    d.point((10, 11), "#ffe199")
            elif tile in (11, 12):
                d.rectangle((0, 0, 15, 15), "#d9cba7" if tile == 11 else "#567279")
                d.line((0, 15, 15, 15, 15, 0), "#ada78e" if tile == 11 else "#435760")
                d.point((5, 5), "#f4dfb6" if tile == 11 else "#6c8285")
            elif tile == 13:
                d.rectangle((0, 0, 15, 15), "#344757")
                d.line((0, 3, 15, 3), "#485d69")
                d.line((0, 11, 15, 11), "#293946")
                d.line((4, 4, 4, 10), "#293946")
                d.line((12, 12, 12, 15), "#293946")
            elif tile in (14, 15, 16):
                colors = ("#b75e50", "#398fa4", "#43856b")
                d.rectangle((0, 0, 15, 15), colors[tile-14])
                d.line((0, 15, 15, 15, 15, 0), "#3c5361")
                d.line((4, 8, 8, 4, 12, 8, 8, 12, 4, 8), "#f4d0a1")
            elif tile == 17:
                d.line((8, 9, 8, 14), "#725956", 3)
                d.rectangle((2, 3, 13, 10), "#bd916a", INK)
                d.line((4, 5, 10, 5), "#ffe2a9")
                d.line((4, 7, 8, 7), "#775b54")
            elif tile == 18:
                shape(d, "#ab836c", (0, 13), (3, 5), (9, 2), (13, 6), (15, 13), (8, 15))
                d.line((2, 11, 5, 6, 9, 4), "#e2aa84", 2)
            elif tile == 19:
                for x,y in [(4,7),(9,12),(12,5)]:
                    d.line((x, y, x-1, y+3), "#5b956e")
                    d.line((x-1, y, x+1, y), "#f8dda0")
                    d.point((x, y-1), "#fff0bb")
            atlas.paste(tile_im, (tile*16,row*16))
    save(atlas, "tiles")


def people():
    atlas, _ = art(192, 120)
    for look, shirt in enumerate(("#f8be74", "#f4e3bf", "#7bbdb1", "#d7806c", "#acc57d", "#8bb4d3")):
        for facing in range(4):
            for step in range(3):
                im, d = art(16,20)
                lift = int(step != 0)
                d.ellipse((2, 16, 13, 19), "#31495385")
                d.rectangle((4, 14-lift, 6, 17-(step==1)*2), "#3a5669", INK)
                d.rectangle((9, 14-lift, 11, 17-(step==2)*2), "#3a5669", INK)
                shape(d, shirt, (5, 9-lift), (10, 9-lift), (13, 12-lift), (12, 15-lift), (3, 15-lift), (2, 12-lift))
                shape(d, "#eeb686", (3, 5-lift), (5, 2-lift), (10, 2-lift), (12, 5-lift), (12, 8-lift), (10, 10-lift), (5, 10-lift), (3, 8-lift))
                d.line((4, 4-lift, 11, 4-lift), INK, 3)
                d.line((5, 2-lift, 9, 2-lift), shirt)
                if facing == 0:
                    for x in (5,10):
                        d.point((x, 7-lift), INK)
                elif facing == 3:
                    d.rectangle((4,5-lift,11,8-lift),INK)
                    d.rectangle((5,11-lift,10,14-lift),"#48646c",INK)
                else:
                    x = 4 if facing == 1 else 11
                    d.point((x,7-lift),INK)
                    d.line((x,4-lift,x+(-2 if facing == 1 else 2),4-lift),shirt,2)
                atlas.alpha_composite(im, ((facing*3+step)*16, look*20))
    save(atlas, "people")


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


def scenes():
    for theme in range(4):
        sky = ("#90c9cb","#80b9cb","#9bc9ac","#dea481")[theme]
        far = ("#688f91","#478da2","#629889","#b07571")[theme]
        near = ("#779b7c","#559e9c","#76996e","#b97f60")[theme]
        ground = ("#89ad7b","#8eb4a2","#88aa72","#cd9d72")[theme]
        im, d = art(240,140,sky)
        rng = random.Random(391+theme)
        d.ellipse((168,9,188,29),"#ffe2a6")
        for x,y in [(17,18),(40,23),(104,12),(125,22),(198,33)]:
            d.polygon([(x,y+3),(x+6,y),(x+18,y),(x+24,y+3),(x+40,y+3),(x+42,y+5),(x,y+5)],"#e0e1b5")
        d.polygon([(0,62),(26,44),(45,49),(78,32),(98,52),(125,59),(161,40),(184,47),(211,36),(239,54),(239,95),(0,95)],far)
        d.polygon([(0,62),(33,68),(70,53),(126,69),(176,60),(216,66),(239,55),(239,105),(0,105)],near)
        d.polygon([(0,89),(46,84),(82,89),(119,79),(162,83),(207,77),(239,83),(239,139),(0,139)],ground)
        for _ in range(80):
            x,y=rng.randrange(240),rng.randrange(90,140)
            d.line((x,y,x+rng.randrange(1,5),y),near)
        for x,y,w in [(28,116,77),(139,85,79)]:
            d.ellipse((x,y,x+w,y+13),near)
            d.arc((x,y-2,x+w,y+12),185,355,"#d4d7a1")
        save(im,f"scene-{theme}")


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
    im, d = art(208, 180, "#498e99")
    d.polygon([(0,0),(208,0),(208,108),(193,113),(180,128),(183,138),(166,158),
               (148,160),(132,148),(117,150),(105,141),(89,150),(65,145),
               (52,158),(30,155),(17,163),(0,156)], "#e7c995", "#324956")
    d.polygon([(0,0),(208,0),(208,104),(190,110),(176,127),(179,137),(164,152),
               (148,154),(130,142),(114,143),(103,135),(88,143),(65,139),
               (50,152),(29,148),(15,155),(0,151)], "#91b887")
    d.polygon([(0,0),(146,0),(130,12),(140,27),(121,42),(99,41),(78,59),
               (51,63),(35,73),(0,66)], "#c19577")
    d.polygon([(208,39),(208,103),(190,110),(176,127),(157,122),(149,108),
               (131,100),(139,81),(161,78),(178,62),(182,49)], "#6e9a80")
    for x,y in [(15,17),(39,25),(62,12),(74,34),(122,14),(154,18),(176,27)]:
        shape(d,"#a87a67",(x-7,y+6),(x,y-6),(x+8,y+6))
        d.line((x-3,y,x,y-5,x+3,y),"#f3d9a8")
    for x,y in [(160,70),(182,82),(183,98),(154,107),(185,59)]:
        d.line((x-5,y,x+4,y,x+8,y+3,x+4,y+5,x-8,y+5), "#4d8290", 2)
    for x,y in [(16,96),(39,107),(61,85),(84,102),(115,57),(128,115),(111,120),(193,30)]:
        d.polygon([(x-3,y+3),(x,y-4),(x+4,y+3)], "#5d8c6f")
        d.line((x,y+3,x,y+5),"#7e725e")
    for x,y in [(7,171),(52,165),(82,159),(113,168),(148,172),(188,158),(189,143)]:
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


tiles()
people()
beasts()
scenes()
details()
atlas()
audio()

if len(sys.argv)>2:
    sheet,d=art(400,270,"#314554")
    for i in range(10):
        im=Image.open(ROOT/f"beast-{i}.png")
        sheet.alpha_composite(im,((i%5)*80+8,(i//5)*68))
        d.text(((i%5)*80+9,(i//5)*68+53),["Smog","Skim","Burr","Rev","Wick","Gulp","Lock","Sedge","Knap","Pogo"][i],fill="#f7dbab")
    for i in range(4):
        im=Image.open(ROOT/f"scene-{i}.png").resize((96,56),Image.Resampling.NEAREST)
        sheet.alpha_composite(im,(i*100+2,138))
    sheet.alpha_composite(Image.open(ROOT/"tiles.png").crop((0,0,336,64)),(32,200))
    sheet.save(sys.argv[2])
