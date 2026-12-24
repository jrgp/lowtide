package game

import (
	"fmt"
	"strings"
)

// Every town's clinic and shop is a small room behind its building's door, appended to World
// after the outdoor maps and gyms (FirstRoom onwards, two per town: clinic, then shop). Rooms
// are ordinary shared maps: the door in the town and the door in the room's bottom wall are
// joined like a gym's, so leaving puts a rider on the tile in front of the town door, facing
// down. A room borrows its town's Theme and Backdrop (potted plants, crates and battle scene)
// and Room picks its row of floors, walls and furniture in rooms.png.
//
// In a room's layout @ marks where its nurse or clerk stands, on the floor behind a Counter;
// riders talk to them across it (Map.Reaches).
type room struct {
	Town     int
	Kind     string // clinic or shop
	Subtitle string
	Staff    NPC // placed on the layout's @
	layout   string
}

// FirstRoom is the map id of rooms[0].
const FirstRoom = 28

var rooms = []room{
	{0, "clinic", "Sea breeze and fresh linen", NPC{Look: 6, Name: "Nurse Jo", Role: "heal", Text: "First stop on the coast? Your party and moves are fully restored."}, `
###########
#vY_X@X_Yv#
#___KKK___#
#_________#
#Z_______Z#
#Z__nn___Z#
#_________#
#v_______v#
#####D#####
`},
	{0, "shop", "Supplies for the open road", NPC{Look: 7, Name: "Clerk Sol", Role: "shop", Text: "Grab supplies before you hit the road. Snares on the left, tonics on the right."}, `
##########
#YYY@YYcc#
#__KKK___#
#________#
#tt__YY__#
#________#
#v______v#
####D#####
`},
	{2, "clinic", "A cool room off the harbor", NPC{Look: 22, Name: "Nurse Coral", Role: "heal", Text: "Salt spray is rough on a team. Your party and moves are fully restored."}, `
##########
#vZ__X@XY#
#_Z__KKK_#
#________#
#Z______v#
#Z_______#
#______nn#
#v_______#
####D#####
`},
	{2, "shop", "Fresh off the boat", NPC{Look: 23, Name: "Clerk Marlin", Role: "shop", Text: "Fresh off the boat! Stock up before the Water Gym."}, `
#########
#YY@YYcc#
#_KKK___#
#_______#
#YY__tt_#
#_______#
#cc___YY#
#_______#
###D#####
`},
	{4, "clinic", "Rest under the potted palms", NPC{Look: 25, Name: "Nurse Fern", Role: "heal", Text: "Grass stains and scrapes, all patched up. Your party and moves are fully restored."}, `
###########
#vv_X@X_YY#
#___KKK___#
#_________#
#Z_Z___Z_Z#
#Z_Z___Z_Z#
#_________#
#vnn_____v#
#####D#####
`},
	{4, "shop", "Seeds, snares and sundries", NPC{Look: 26, Name: "Clerk Basil", Role: "shop", Text: "Pick up a few snares; the grass around here is full of surprises."}, `
##########
#cc_YY@YY#
#____KKK_#
#________#
#YY_cc_tt#
#________#
#vv____YY#
####D#####
`},
	{6, "clinic", "Thick adobe walls keep it cool", NPC{Look: 28, Name: "Nurse Rosa", Role: "heal", Text: "Drink some water; the mesa sun is no joke. Your party and moves are fully restored."}, `
###########
#v_YX@XY_v#
#___KKK___#
#_________#
#Z_Z___vv_#
#Z_Z______#
#_________#
#_______nn#
#v_______v#
#####D#####
`},
	{6, "shop", "Tonics kept in the shade", NPC{Look: 29, Name: "Clerk Tomas", Role: "shop", Text: "Tonics keep cool in the shade back here. Take what you need."}, `
##########
#YY@YY_cc#
#_KKK____#
#________#
#___tt_YY#
#________#
#cc____YY#
#________#
#####D####
`},
	{10, "clinic", "Quiet as the cypress grove", NPC{Look: 31, Name: "Nurse Pearl", Role: "heal", Text: "Rest a while and listen to the cypress. Your party and moves are fully restored."}, `
############
#Z_vX@XvY_Z#
#Z__KKK___Z#
#__________#
#__nn__nn__#
#__________#
#Z________v#
#Z________v#
#####D######
`},
	{10, "shop", "Sorted the same way since opening day", NPC{Look: 32, Name: "Clerk Otto", Role: "shop", Text: "Everything a rider needs, sorted the same way since I opened."}, `
###########
#YYYY@YYYY#
#___KKK___#
#_________#
#_YY___YY_#
#_________#
#tt_____cc#
#####D#####
`},
	{11, "clinic", "Warm beds below the pass", NPC{Look: 34, Name: "Nurse Sage", Role: "heal", Text: "Thin air wears a team down. Your party and moves are fully restored."}, `
##########
#YX@XY_vv#
#_KKK____#
#________#
#Z__Z__Z_#
#Z__Z__Z_#
#________#
#v______v#
######D###
`},
	{11, "shop", "Packs, tonics and trail rations", NPC{Look: 35, Name: "Clerk Reyes", Role: "shop", Text: "Heading up the pass? Pack extra tonics; the cold bites."}, `
#########
#cc_Y@YY#
#___KKK_#
#_______#
#YY___YY#
#_______#
#YY___cc#
#_______#
####D####
`},
	{12, "clinic", "Cool coquina and a quiet ward", NPC{Look: 37, Name: "Nurse Marisol", Role: "heal", Text: "Sea air and old stone; sit and rest. Your party and moves are fully restored."}, `
############
#v_YX@XY__v#
#___KKK____#
#__________#
#v_Z_Z_Z_Z_#
#__Z_Z_Z_Z_#
#__________#
#vv______vv#
######D#####
`},
	{12, "shop", "Goods behind old stone walls", NPC{Look: 38, Name: "Clerk Pedro", Role: "shop", Text: "Snares and tonics, as dependable as the Castillo's old walls."}, `
##########
#YY_Y@Ycc#
#___KKK__#
#________#
#cc__YY__#
#________#
#tt____YY#
#________#
#####D####
`},
	{13, "clinic", "Bunks and a warm stove", NPC{Look: 40, Name: "Nurse Linnea", Role: "heal", Text: "Warm up by the stove. Your party and moves are fully restored."}, `
###########
#Z_YX@XY_Z#
#Z__KKK__Z#
#_________#
#_________#
#cc_nn____#
#_________#
#v_______v#
#####D#####
`},
	{13, "shop", "Last shop before the snow", NPC{Look: 41, Name: "Clerk Bjorn", Role: "shop", Text: "Last shop before the snow. Stock up, friend."}, `
##########
#YY@YY_cc#
#_KKK____#
#________#
#cc___YY_#
#________#
#v____tt_#
####D#####
`},
}

// withRooms appends a map for every room to the authored maps.
func withRooms(maps []Map) []Map {
	if len(maps) != FirstRoom {
		panic(fmt.Sprintf("rooms start at map %d, after %d maps", FirstRoom, len(maps)))
	}
	for i, r := range rooms {
		town := maps[r.Town]
		// "St. Augustine Clinic" is too wide for a two-line dialogue title on small screens.
		name := strings.TrimPrefix(town.Name, "St. ") + " Clinic"
		if r.Kind == "shop" {
			name = strings.TrimPrefix(town.Name, "St. ") + " Shop"
		}
		rows := strings.Split(strings.Trim(r.layout, "\n"), "\n")
		staff := r.Staff
		for y, row := range rows {
			if x := strings.IndexByte(row, '@'); x >= 0 {
				staff.X, staff.Y = x, y
			}
		}
		maps = append(maps, Map{Name: name, Subtitle: r.Subtitle, Theme: town.Theme, Backdrop: town.Backdrop,
			NPCs: []NPC{staff}, Room: i + 1, layout: strings.ReplaceAll(r.layout, "@", "_")})
	}
	return maps
}

// roomDoorways joins each room's door to its town building's.
func roomDoorways() []doorway {
	var out []doorway
	for i, r := range rooms {
		in := Pos{Map: FirstRoom + i, X: -1}
		for y, row := range strings.Split(strings.Trim(r.layout, "\n"), "\n") {
			if x := strings.IndexByte(row, 'D'); x >= 0 {
				in.X, in.Y = x, y
			}
		}
		out = append(out, doorway{RoomDoor(r.Town, r.Kind), in})
	}
	return out
}

// RoomDoor is the door tile of town's clinic or shop building.
func RoomDoor(town int, kind string) Pos {
	for _, s := range buildingSpecs[town] {
		if s.Kind == kind {
			return Pos{town, s.X + s.door(), s.Y + s.H - 1}
		}
	}
	panic(fmt.Sprintf("map %d has no %s", town, kind))
}

// RoomOf returns the map id of town's clinic or shop, or -1.
func RoomOf(town int, kind string) int {
	for i, r := range rooms {
		if r.Town == town && r.Kind == kind {
			return FirstRoom + i
		}
	}
	return -1
}

// Reaches reports whether a rider at x, y facing dir can talk to n: n stands on the next tile
// that way, or across a counter on the tile beyond it.
func (m Map) Reaches(x, y, dir int, n NPC) bool {
	nx, ny := x+DX[dir], y+DY[dir]
	if n.X == nx && n.Y == ny {
		return true
	}
	return m.Tile(nx, ny) == Counter && n.X == nx+DX[dir] && n.Y == ny+DY[dir]
}

// ServiceFront is where a rider stands to talk to n: across the counter in front of a clinic
// nurse or shop clerk, or the tile below anyone else.
func (m Map) ServiceFront(id int, n NPC) Pos {
	if m.Tile(n.X, n.Y+1) == Counter {
		return Pos{id, n.X, n.Y + 2}
	}
	return Pos{id, n.X, n.Y + 1}
}
