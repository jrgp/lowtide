package game

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strconv"
)

// buildings.json describes how every town building is drawn: its footprint in the layout
// (the Roof/Wall/Door block whose top-left tile is X, Y), the roof shape and colour, the wall
// material and what kind of building it is. tools/assetgen/lpc.py reads the same file to
// paint each town's town-<id>.png sheet, laying the buildings left to right in file order.
//
//go:embed buildings.json
var buildingsJSON []byte

// BuildingSpec is one entry of buildings.json.
type BuildingSpec struct {
	X, Y, W, H int
	// Rows of the footprint drawn as roof; the rest are wall. Defaults to 2.
	RoofRows int    `json:"r"`
	Kind     string `json:"kind"`  // clinic, shop, gym, house, hall, fortress, lodge, ...
	Shape    string `json:"roof"`  // hip, flat, steep, gambrel or fort (battlements)
	Color    string `json:"color"` // roof colour
	Wall     string `json:"wall"`
	// Door is the wall column, from the left, where a door is drawn, or -1 for none. Gyms and
	// other enterable buildings need their Door tile there.
	Door *int `json:"door,omitempty"`
}

// Building is a drawn town building: its footprint in tiles and where its art lies in the
// town's sheet.
type Building struct {
	X, Y, W, H int
	Shape      string
	SheetX     int // pixel offset of the building's art in town-<id>.png
	// Door is the column, from the left, of the door drawn on the front wall, or -1.
	Door int
}

// door is the drawn door's column, matching tools/assetgen/lpc.py: clinics and shops have
// none, and the rest default to the middle of the front.
func (s BuildingSpec) door() int {
	switch {
	case s.Kind == "clinic" || s.Kind == "shop":
		return -1
	case s.Door != nil:
		return *s.Door
	}
	return s.W / 2
}

// BuildingRise is how many rows of roof art a building raises above its footprint; the art
// is the footprint's width and its height plus BuildingRise rows tall.
const BuildingRise = 3

var buildingSpecs = func() map[int][]BuildingSpec {
	var raw map[string][]BuildingSpec
	if err := json.Unmarshal(buildingsJSON, &raw); err != nil {
		panic(err)
	}
	out := map[int][]BuildingSpec{}
	for k, v := range raw {
		id, err := strconv.Atoi(k)
		if err != nil {
			panic(err)
		}
		out[id] = v
	}
	return out
}()

// BuildingSpecs returns map id's building descriptions, in sheet order.
func BuildingSpecs(id int) []BuildingSpec { return buildingSpecs[id] }

// footprints finds every Roof/Wall/Door block, scanning rows top to bottom.
func (m Map) footprints() []Building {
	var out []Building
	for y := range m.H {
		for x := range m.W {
			if m.Tile(x, y) != Roof || m.Tile(x-1, y) == Roof || m.Tile(x, y-1) == Roof {
				continue
			}
			b := Building{X: x, Y: y}
			for m.Tile(x+b.W, y) == Roof {
				b.W++
			}
			for t := m.Tile(x, y+b.H); t == Roof || t == Wall || t == Door; t = m.Tile(x, y+b.H) {
				b.H++
			}
			out = append(out, b)
		}
	}
	return out
}

// Buildings lists the footprints drawn as buildings on map id; only towns draw them.
func (m Map) Buildings(id int) []Building {
	if !m.Town() {
		return nil
	}
	var out []Building
	for _, b := range m.footprints() {
		off := 0
		for _, s := range buildingSpecs[id] {
			if s.X == b.X && s.Y == b.Y {
				b.Shape = s.Shape
				b.SheetX = off
				b.Door = s.door()
				out = append(out, b)
				break
			}
			off += s.W * 32
		}
	}
	return out
}

// checkBuildings reports any mismatch between map id's layout and its building specs.
func (m Map) checkBuildings(id int) error {
	specs := buildingSpecs[id]
	if !m.Town() {
		if len(specs) > 0 {
			return fmt.Errorf("map %d is not a town but has building specs", id)
		}
		return nil
	}
	found := m.footprints()
	if len(found) != len(specs) {
		return fmt.Errorf("map %d: %d building footprints but %d specs", id, len(found), len(specs))
	}
	for _, s := range specs {
		ok := false
		for _, b := range found {
			ok = ok || b.X == s.X && b.Y == s.Y && b.W == s.W && b.H == s.H
		}
		if !ok {
			return fmt.Errorf("map %d: no %dx%d footprint at %d,%d", id, s.W, s.H, s.X, s.Y)
		}
		r := s.RoofRows
		if r == 0 {
			r = 2
		}
		if r < 1 || r >= s.H || s.W < 3 {
			return fmt.Errorf("map %d: building at %d,%d is too small for %d roof rows", id, s.X, s.Y, r)
		}
		for y := s.Y; y < s.Y+s.H; y++ {
			for x := s.X; x < s.X+s.W; x++ {
				want := Wall
				if y < s.Y+r {
					want = Roof
				}
				if t := m.Tile(x, y); t != want && !(t == Door && y == s.Y+s.H-1) {
					return fmt.Errorf("map %d: building at %d,%d has %q at %d,%d", id, s.X, s.Y, tileRunes[t], x, y)
				}
			}
		}
		for x := s.X; x < s.X+s.W; x++ {
			if m.Tile(x, s.Y+s.H-1) == Door && (s.Door == nil || *s.Door != x-s.X) {
				return fmt.Errorf("map %d: building at %d,%d must draw its door at column %d", id, s.X, s.Y, x-s.X)
			}
		}
		switch s.Shape {
		case "hip", "flat", "steep", "gambrel", "fort":
		default:
			return fmt.Errorf("map %d: unknown roof %q", id, s.Shape)
		}
	}
	return nil
}

// shade is the percentage of a character's body that the building's art hides in footprint
// column col, k rows above the footprint. The values are conservative bounds measured from
// the town sheets; internal/web's occlusion test checks them against the art.
func (b Building) shade(k, col int) int {
	edge := col == 0 || col == b.W-1
	switch k {
	case 1:
		return 100
	case 2:
		if edge {
			return 85
		}
		return 100
	case 3:
		if b.Shape == "flat" || b.Shape == "gambrel" || b.Shape == "fort" {
			return 0
		}
		if edge {
			return 30
		}
		return 75
	}
	return 0
}
