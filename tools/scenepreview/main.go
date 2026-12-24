// Command scenepreview renders whole maps with their artwork for visual review.
//
//	go run ./tools/scenepreview -assets internal/web/dist/assets -out build/scenes
package main

import (
	"flag"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"slices"

	"lowtide/internal/game"
	"lowtide/internal/scenery"
)

func main() {
	assets := flag.String("assets", "internal/web/dist/assets", "directory of generated assets")
	out := flag.String("out", "build/scenes", "output directory")
	flag.Parse()
	sheets := map[string]image.Image{}
	load := func(name string) image.Image {
		if im, ok := sheets[name]; ok {
			return im
		}
		f, err := os.Open(filepath.Join(*assets, name))
		if err != nil {
			log.Fatal(err)
		}
		defer f.Close()
		im, err := png.Decode(f)
		if err != nil {
			log.Fatal(err)
		}
		sheets[name] = im
		return im
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	for id, m := range game.World {
		s := scenery.Build(id, m)
		dst := image.NewRGBA(image.Rect(0, 0, s.W, s.H))
		put := func(sp scenery.Sprite) {
			r := image.Rect(sp.X, sp.Y, sp.X+sp.Src.Dx(), sp.Y+sp.Src.Dy())
			draw.Draw(dst, r, load(sp.Sheet), sp.Src.Min, draw.Over)
		}
		for _, sp := range s.Ground {
			put(sp)
		}
		for _, sp := range s.Water {
			put(sp)
		}
		for _, sp := range s.Foam {
			put(sp)
		}
		objects := slices.Clone(s.Objects)
		for _, n := range m.NPCs {
			objects = append(objects, scenery.Person(n.Look, n.X, n.Y, 0, 0))
		}
		slices.SortStableFunc(objects, func(a, b scenery.Sprite) int { return a.Depth - b.Depth })
		for _, sp := range objects {
			put(sp)
		}
		f, err := os.Create(filepath.Join(*out, fmt.Sprintf("map-%d.png", id)))
		if err != nil {
			log.Fatal(err)
		}
		if err := png.Encode(f, dst); err != nil {
			log.Fatal(err)
		}
		f.Close()
	}
}
