package game

import (
	"fmt"
	"strings"
)

// Map layouts use one rune per tile, in tile-constant order:
//
//	.  Lawn      =  Road       ,  Sand      ~  Surf      "  Brush     P  Palm      T  Pine
//	F  Fence     R  Roof       W  Wall      D  Door      +  Walk      _  Floor     #  Edge
//	f  FireMat   w  WaterMat   g  GrassMat  S  SignTile  o  Stone     *  Flower    -  RoadLower
//
// Exits are never written into layouts: they are derived from links and doorways below.
const tileRunes = `.=,~"PTFRWD+_#fwgSo*-`

// Sides of a map, numbered like the movement directions in DX/DY.
const (
	South = iota
	West
	East
	North
)

// link joins map A's Side edge to map B's opposite edge. Each edge has one opening: the
// contiguous run of passable tiles on that border (corners excluded). Both openings must
// be the same length; the offset along the run is preserved, so walking off one map lands
// on the matching tile one step inside the other. Exits in both directions are derived.
type link struct{ A, Side, B int }

// doorway joins two door tiles; arriving through a door lands on its one passable,
// non-door neighbour.
type doorway struct{ A, B Pos }

var links = []link{
	{0, West, 1},   // Del Mar - Sunline
	{0, East, 14},  // Del Mar - Overseas Road
	{0, North, 15}, // Del Mar - Orange Grove
	{1, North, 10}, // Sunline - Carmel
	{14, North, 2}, // Overseas Road - Key Largo
	{14, South, 21},
	{15, North, 4}, // Orange Grove - Palmetto
	{10, East, 16}, // Carmel - Mission Road
	{16, East, 4},  // Mission Road - Palmetto
	{10, North, 5}, // Carmel - Red Grade
	{5, North, 6},  // Red Grade - Mesa Vista
	{4, East, 3},   // Palmetto - Sawgrass
	{3, East, 2},   // Sawgrass - Key Largo
	{4, North, 17}, // Palmetto - Ridge Trail
	{17, North, 11},
	{2, North, 18}, // Key Largo - Cypress Trail
	{18, North, 12},
	{6, East, 11},  // Mesa Vista - Sierra Vista
	{11, East, 19}, // Sierra Vista - Old Spanish Trail
	{19, East, 12},
	{11, North, 20}, // Sierra Vista - Alpine Pass
	{20, North, 13},
}

var doorways = []doorway{
	{Pos{2, 25, 9}, Pos{7, 8, 14}},
	{Pos{4, 25, 9}, Pos{8, 8, 14}},
	{Pos{6, 25, 9}, Pos{9, 8, 14}},
	{Pos{10, 25, 9}, Pos{22, 8, 14}},
	{Pos{11, 25, 9}, Pos{23, 8, 14}},
	{Pos{12, 24, 11}, Pos{26, 0, 7}},
	{Pos{13, 25, 9}, Pos{27, 0, 7}},
	{Pos{26, 16, 7}, Pos{24, 8, 14}},
	{Pos{27, 16, 7}, Pos{25, 8, 14}},
}

var World = buildWorld([]Map{
	0: {Name: "Del Mar", Subtitle: "The coast is clear", Region: &RegionPoint{112, 184}, Landing: &RegionPoint{6, 12},
		NPCs: []NPC{
			{7, 10, 6, "Nurse Jo", "heal", "First stop on the coast? Your party and moves are fully restored."},
			{14, 10, 7, "Clerk Sol", "shop", "Grab supplies before you hit the road. Snares on the left, tonics on the right."},
			{19, 10, 8, "Old Gus", "guide", "Welcome to Del Mar, rider! Sunline follows the coast west to Carmel, Overseas Road heads east to Key Largo and Orange Grove runs north to Palmetto. Step into tall grass to find wild monsters."},
		},
		layout: `
####################==##########
#...................==.........#
#.....*..P..........==.......*.#
#............P.....*==P..P..*..#
#...................==.....P...#
#.P........PP......*==.*.......#
#....RRRRR..RRRRR...==.RRRRR.P.#
#....RRRRR..RRRRR...==.RRRRR...#
#.P..WWWWW..WWWWW...==.WWWWW...#
#....WWWWW..WWWWW...==SWWWWW...#
#...++++S+++++++++++==++++++...#
================================
--------------------------------
#...++++++++++++++++++++++++...#
#...++++++++++++++++++++++++...#
#.P............................#
#...FFFFFFFF...........FFFFF...#
#.*............................#
#,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,#
#,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,#
#,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,#
#~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~#
#~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~#
################################
`},
	1: {Name: "Sunline", Subtitle: "Dunes & beach grass", Theme: 1, Region: &RegionPoint{38, 164}, Landing: &RegionPoint{16, 11},
		NPCs: []NPC{
			{17, 9, 9, "Dale", "trainer", "Up for a practice match?"},
		},
		layout: `
###==###########################
#..==..........................#
#..==P.*P..........P......P....#
#..==....P..P..*......*...*....#
#..==.......*.*....."""""""""P.#
#.P==......P........"""""""""P.#
#..==..............."""""""""..#
#.P==""""""""......."""""""""..#
#..==""""""""......."""""""""P.#
#..==""""""""......P"""""""""..#
#..==""""""""....+......P..P...#
#===============================
#-------------------------------
#..................*...P...P...#
#.P........"""""""""P.P....P...#
#...P......"""""""""...........#
#.P...P..PP"""""""""...........#
#.*.....P.."""""""""...........#
#,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,#
#,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,#
#,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,#
#~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~#
#~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~#
################################
`},
	2: {Name: "Key Largo", Subtitle: "Harbor of the Water Gym", Theme: 2, Region: &RegionPoint{186, 132}, Landing: &RegionPoint{16, 12},
		NPCs: []NPC{
			{7, 10, 22, "Nurse Coral", "heal", "Salt spray is rough on a team. Your party and moves are fully restored."},
			{14, 10, 23, "Clerk Marlin", "shop", "Fresh off the boat! Stock up before the Water Gym."},
			{19, 10, 24, "Skipper Wade", "guide", "Ahoy! The gym entrance is uphill, beneath the far-right roof."},
		},
		layout: `
####################==##########
#...................==.........#
#...PP.*.P..........==..P...*..#
#..........*........==P.....P..#
#.P....P..*.........==.........#
#...........*.......==.P.......#
#....RRRRR..RRRRR...==.RRRRR...#
#....RRRRR..RRRRR...==.RRRRR...#
#....WWWWW..WWWWW...==.WWWWW...#
#....WWWWW..WWWWW...==SWWDWW...#
#...++++S+++++++++++==++++++...#
===============================#
-------------------------------#
#...++++++++++==++++++++++++.P.#
#...++++++++++==++++++++++++...#
#.............==...............#
#...FFFFFFFF..==S......FFFFF...#
#.............==.............*.#
#,,,,,,,,,,,,,==,,,,,,,,,,,,,,,#
#,,,,,,,,,,,,,==,,,,,,,,,,,,,,,#
#,,,,,,,,,,,,,==,,,,,,,,,,,,,,,#
#~~~~~~~~~~~~~==~~~~~~~~~~~~~~~#
#~~~~~~~~~~~~~==~~~~~~~~~~~~~~~#
##############==################
`},
	3: {Name: "Sawgrass", Subtitle: "The inland wetlands", Theme: 3, Backdrop: 2, Region: &RegionPoint{149, 132}, Landing: &RegionPoint{16, 11},
		NPCs: []NPC{
			{17, 9, 10, "Marsh", "trainer", "Up for a practice match?"},
		},
		layout: `
################################
#..............................#
#..*.......T.T.*........T......#
#...*..*..T.*.........T....*.*.#
#..~~~~~~~~..T...T.."""""""""..#
#..~~~~~~~~........."""""""""..#
#.............T....."""""""""..#
#..T.""""""""......."""""""""..#
#...."""""""".T....."""""""""T.#
#.T..""""""""......*"""""""""..#
#....""""""""....+.............#
================================
--------------------------------
#.........T.T.T*....T..........#
#.........."""""""""........T..#
#....T....."""""""""..T.T...T..#
#.....T...."""""""""~~~~~~~~~..#
#....*....."""""""""~~~~~~~~~..#
#.T.T...............~~~~~~~~~..#
#........T....T.T.TT..TT.......#
#.T..................T.T...T...#
#.....T.....T....TT..........T.#
#..............................#
################################
`},
	4: {Name: "Palmetto", Subtitle: "Home of the Grass Gym", Theme: 4, Region: &RegionPoint{112, 132}, Landing: &RegionPoint{16, 12},
		NPCs: []NPC{
			{7, 10, 25, "Nurse Fern", "heal", "Grass stains and scrapes, all patched up. Your party and moves are fully restored."},
			{14, 10, 26, "Clerk Basil", "shop", "Pick up a few snares; the grass around here is full of surprises."},
			{19, 10, 27, "Grower Ivy", "guide", "Mind the orchard rows on your way. The gym entrance is uphill, beneath the far-right roof."},
		},
		layout: `
####################==##########
#...................==.........#
#...*....*..........==.......T.#
#.*T..T..........T..==..T......#
#...................==....*....#
#......T.T......T*..==*....T...#
#....RRRRR..RRRRR...==.RRRRR...#
#....RRRRR..RRRRR...==.RRRRR...#
#.T..WWWWW..WWWWW...==.WWWWW...#
#.T..WWWWW..WWWWW...==SWWDWW...#
#...++++S+++++++++++==++++++...#
================================
--------------------------------
#...++++++++++==++++++++++++...#
#...++++++++++==++++++++++++...#
#.............==...............#
#...FFFFFFFF..==S......FFFFF...#
#.............==.............T.#
#.............==.*...TTT...T...#
#.*..........T==.......TT..T...#
#...T.......*.==......T......T.#
#.......T*....==.......T.......#
#.............==...............#
##############==################
`},
	5: {Name: "Red Grade", Subtitle: "A climb through red rock", Theme: 5, Backdrop: 3, Region: &RegionPoint{38, 102}, Landing: &RegionPoint{12, 16},
		NPCs: []NPC{
			{12, 10, 11, "June", "trainer", "Up for a practice match?"},
		},
		layout: `
####==##################
#...==...*...*.........#
#...==..ooooooooooooooo#
#.*.==.....T..T...T....#
#...==.................#
#...===============....#
#...===============....#
#T...............==.TT.#
#.*....""""".."".==....#
#....T.""""".."".==.*..#
#oooooo""""".."".==....#
#......"""""+""".==...T#
#"""...""""""""".==.T..#
#"""...""""""""".==....#
#""".............==..T.#
#""".............==....#
#""".==============....#
#""".==============....#
#....==..""""""""""""..#
#....==..""""""""""""..#
#*...==..""""""""""""..#
#..T.==.T..............#
#....==..oooooooooooooo#
#.T..==.........*......#
#T...==."""""""""".T...#
#....==."""""""""".....#
#.T..==."""""""""".....#
#ooo.==."""""""""".....#
#....==.""""""""""..T..#
#....==.....*.....*..T.#
#.*..==.T.........T..*.#
#####==#################
`},
	6: {Name: "Mesa Vista", Subtitle: "Home of the Fire Gym", Theme: 6, Region: &RegionPoint{38, 72}, Landing: &RegionPoint{16, 12},
		NPCs: []NPC{
			{7, 10, 28, "Nurse Rosa", "heal", "Drink some water; the mesa sun is no joke. Your party and moves are fully restored."},
			{14, 10, 29, "Clerk Tomas", "shop", "Tonics keep cool in the shade back here. Take what you need."},
			{19, 10, 30, "Prospector Jay", "guide", "Struck it lucky yet? The gym entrance is uphill, beneath the far-right roof."},
		},
		layout: `
################################
#..............................#
#...T...........T...T..T.......#
#..ooooooooooooooooooooooooo...#
#..ooooooooooooooooooooooooo...#
#.......T........*.......T.T...#
#....RRRRR..RRRRR......RRRRR.T.#
#....RRRRR..RRRRR......RRRRR...#
#....WWWWW..WWWWW......WWWWW...#
#....WWWWW..WWWWW......WWDWW...#
#...++++S+++++++++++++++++++...#
#===============================
#-------------------------------
#...++++++++++==++++++++++++.*.#
#.T.++++++++++==++++++++++++...#
#.............==...............#
#...FFFFFFFF..==S......FFFFF.T.#
#.............==.............T.#
#.T.T.........==...............#
#....ooooooooo==oooooooooooo...#
#....ooooooooo==oooooooooooo...#
#......*....TT==...........T.T.#
#.............==...............#
##############==################
`},
	7: {Name: "Water Gym", Subtitle: "Train here, then challenge the leader", Theme: 2, Backdrop: 1,
		NPCs: []NPC{
			{7, 8, 12, "Gym Trainer", "trainer", "Here for a warm-up?"},
			{8, 4, 15, "Captain Rio", "trainer", "Let's see what your party can do."},
		},
		layout: `
#################
#_______________#
#_______________#
#_w__wwwwwww__w_#
#____wwwwwww____#
#____wwwwwww____#
#____wwwwwww____#
#____wwwwwww____#
#_w__wwwwwww__w_#
#____wwwwwww____#
#____wwwwwww____#
#____wwwwwww____#
#_______________#
#_______________#
########D########
`},
	8: {Name: "Grass Gym", Subtitle: "Train here, then challenge the leader", Theme: 4, Backdrop: 2,
		NPCs: []NPC{
			{7, 8, 13, "Gym Trainer", "trainer", "Here for a warm-up?"},
			{8, 4, 16, "Gardener Lee", "trainer", "Let's see what your party can do."},
		},
		layout: `
#################
#_______________#
#_______________#
#_g__ggggggg__g_#
#____ggggggg____#
#____ggggggg____#
#____ggggggg____#
#____ggggggg____#
#_g__ggggggg__g_#
#____ggggggg____#
#____ggggggg____#
#____ggggggg____#
#_______________#
#_______________#
########D########
`},
	9: {Name: "Fire Gym", Subtitle: "Train here, then challenge the leader", Theme: 6, Backdrop: 3,
		NPCs: []NPC{
			{7, 8, 14, "Gym Trainer", "trainer", "Here for a warm-up?"},
			{8, 4, 17, "Chief Ash", "trainer", "Let's see what your party can do."},
		},
		layout: `
#################
#_______________#
#_______________#
#_f__fffffff__f_#
#____fffffff____#
#____fffffff____#
#____fffffff____#
#____fffffff____#
#_f__fffffff__f_#
#____fffffff____#
#____fffffff____#
#____fffffff____#
#_______________#
#_______________#
########D########
`},
	10: {Name: "Carmel", Subtitle: "Cypress, cottages and white sand", Theme: 7, Region: &RegionPoint{38, 132}, Landing: &RegionPoint{16, 12},
		NPCs: []NPC{
			{7, 10, 31, "Nurse Pearl", "heal", "Rest a while and listen to the cypress. Your party and moves are fully restored."},
			{14, 10, 32, "Clerk Otto", "shop", "Everything a rider needs, sorted the same way since I opened."},
			{19, 10, 33, "Painter Lark", "guide", "The light here is perfect for painting. Sunline's beach is just south. Mission Road winds east to Palmetto and Red Grade climbs north to Mesa Vista."},
			{17, 19, 15, "Mica", "trainer", "The cliffs make a great place to practice. Show me your best."},
		},
		layout: `
####################==##########
#~,,,,,,*...........==.........#
#~,,,,,,.....*......==.P.......#
#~,,,,,,P.......*...==........P#
#~,,P.P.............==.........#
#~,,,,,,............==......*..#
#~,,.RRRRR..RRRRR...==.RRRRR...#
#~,,.RRRRR..RRRRR...==.RRRRR...#
#~,,.WWWWW..WWWWW...==.WWWWW...#
#~,,.WWWWW..WWWWW...==SWWDWW...#
#~,,++++S+++++++++++==++++++...#
#~,,============================
#~,,----------------------------
#~,,++++++++++==++++++++++++...#
#~,,++++++++++==++++++++++++...#
#~,,,,,,......==...............#
#~,,FFFFFFFF..==S*.....FFFFF...#
#~,,..........==........P...P..#
#~,,,,,,......==...............#
#~,,,,,,......==...............#
#~,,.*......P.==...........*...#
#~,,..........==...............#
#~,,..*.P..*..==...........P...#
##############==################
`},
	11: {Name: "Sierra Vista", Subtitle: "Foothill town beneath the Flying Gym", Theme: 5, Backdrop: 3, Region: &RegionPoint{112, 72}, Landing: &RegionPoint{16, 12},
		NPCs: []NPC{
			{7, 10, 34, "Nurse Sage", "heal", "Foothill trails wear a team down. Your party and moves are fully restored."},
			{14, 10, 35, "Clerk Reyes", "shop", "Heading up the pass? Pack extra tonics; the cold bites."},
			{19, 10, 36, "Hiker Quinn", "guide", "Lace up those boots. Every road meets here: Alpine Pass climbs north to Tahoe, Ridge Trail drops south to Palmetto and the Old Spanish Trail heads east."},
			{17, 18, 16, "Quarry Hand", "trainer", "The foothills are rough on boots. Let's see how your team handles them."},
		},
		layout: `
####################==##########
#.........T.........==.........#
#.ooooooooooooooooo.==........T#
#.ooooooooooooooooo.==.ooooooo.#
#............T......==.T.......#
#.........T.........==...T.....#
#....RRRRR..RRRRR...==.RRRRR...#
#T...RRRRR..RRRRR*..==.RRRRR...#
#....WWWWW.*WWWWW*..==.WWWWW...#
#*...WWWWW..WWWWW...==SWWDWW...#
#...++++S+++++++++++==++++++...#
================================
--------------------------------
#...++++++++++==++++++++++++...#
#T..++++++++++==++++++++++++...#
#.T...........==...............#
#...FFFFFFFF..==S......FFFFF...#
#T............==..........T....#
#.............==...............#
#.ooooooooooo.==..ooooooooooo..#
#Tooooooooooo.==.....T..*......#
#.............==..TT...........#
#T....*.......==.........T.....#
##############==################
`},
	12: {Name: "St. Augustine", Subtitle: "Marshes and the old coastal stone fort", Theme: 3, Backdrop: 2, Region: &RegionPoint{186, 72}, Landing: &RegionPoint{16, 12},
		NPCs: []NPC{
			{7, 10, 37, "Nurse Marisol", "heal", "Marsh air is heavy; sit and rest. Your party and moves are fully restored."},
			{14, 10, 38, "Clerk Pedro", "shop", "Snares and tonics, as dependable as the fort's old walls."},
			{19, 10, 39, "Historian Hale", "guide", "This town is older than any map you carry. The old stone fort is open to explore; its Poison Gym lies beyond the courtyard. Cypress Trail heads south through the swamp to Key Largo."},
			{17, 18, 17, "Marsh Keeper", "trainer", "The fort's old stones keep the marsh air damp. Ready for a match?"},
		},
		layout: `
################################
#.....T...........*...o....o,~~#
#.....*...............o....o,~~#
#.......T.............o....o,~~#
#..............*......o....o,~~#
#...........T.*.......oRRRRo,~~#
#....RRRRR..RRRRR.....oRRRRo,~~#
#....RRRRR.TRRRRR..T..oWWWWo,~~#
#....WWWWW..WWWWW.....oWWWWo,~~#
#T...WWWWW..WWWWW.....oWWWWo,~~#
#...++++S+++++++++++++oooooo,~~#
======================ooDooo,~~#
----------------------------,~~#
#...++++++++++==++++++++++++,~~#
#.T.++++++++++==++++++++++++,~~#
#.............==............,~~#
#...FFFFFFFF..==S...T..FFFFF,~~#
#.T...T.......==......*.....,~~#
#.............==..oooo.oooo.,~~#
#.............==.*oo.....oo.,~~#
#......T...*..==..oo...T.oo.,~~#
#.............==..ooooooooo.,~~#
#.......T.....==.T........T*,~~#
##############==################
`},
	13: {Name: "Tahoe", Subtitle: "Alpine lake, snow country and the high pines", Theme: 8, Backdrop: 3, Region: &RegionPoint{112, 20}, Landing: &RegionPoint{16, 12},
		NPCs: []NPC{
			{7, 10, 40, "Nurse Linnea", "heal", "Warm up by the stove. Your party and moves are fully restored."},
			{14, 10, 41, "Clerk Bjorn", "shop", "Last shop before the snow. Stock up, friend."},
			{19, 10, 42, "Ranger Tess", "guide", "Stay on marked trails up here. That's the lake. Alpine Pass is the only road down the mountain."},
			{17, 18, 14, "Lift Operator", "trainer", "Fresh tracks, cold air, and a friendly challenge?"},
		},
		layout: `
################################
#..~~~~~~~~~~~~~~~~~~~~~~~~~~..#
#..~~~~~~~~~~~~~~~~~~~~~~~~~~.T#
#..~~~~~~~~~~~~~~~~~~~~~~~~~~..#
#.,,,,,,,,,,,,,,,,,,,,,,,,,,,,.#
#........T.*.*..........T......#
#....RRRRR..RRRRR.T....RRRRR...#
#....RRRRR..RRRRR.T....RRRRR.T.#
#....WWWWW..WWWWW.TT.T.WWWWWTT.#
#....WWWWW..WWWWW......WWDWW...#
#...++++S+++++++++++++++++++...#
#==============================#
#------------------------------#
#...++++++++++==++++++++++++...#
#T..++++++++++==++++++++++++.T.#
#.............==...............#
#...FFFFFFFF..==S......FFFFF...#
#.............==...............#
#.............==..*............#
#...........T.==...T...........#
#......T....T.==..TT.T.......T.#
#......T......==...............#
#.......T.....==.T....T...TT...#
##############==################
`},
	14: {Name: "Overseas Road", Subtitle: "A causeway across the keys", Theme: 2, Backdrop: 1, Region: &RegionPoint{186, 164}, Landing: &RegionPoint{16, 11},
		layout: `
#######################==#######
#~~~~~~~~~~~~~~~~~~~~~~==~~~~~~#
#~~~~~~~~~~~~~~~~~~~,,,==,,,,~~#
#~~~~~~~~~~~~~~~~~~~,P,==""",~~#
#~~~~~~~~~~~~~~~~~~~,,,=="""P~~#
#~~~~~~~~~~~~~~~~~~~,,,==""",~~#
#~~~~~~~~~~~~~~~~~~~,,,==""",~~#
#~~~~~~~~~~~~~~~~~~~P,,==""",~~#
#,,,,,,,,P~~~~~~~~~~,,,==,,,,~~#
#,"""""P,P~~~,""""",~~~==~~~~~~#
#,""""",,,~~~,""""",~~~==~~~~~~#
=========================~~~~~~#
-----------------------==~~~~~~#
#,,,,,,,==,,~,,"""",~~~~~~~~~~~#
#,....P,==,,~,P"""",~~~~~~~~~~~#
#~~~~~,,==,,~~~~~~~~~~~~~~~~~~~#
#~~~~~,,==S,~~~~~~~~~~~~~~~~~~~#
#~~~~~,,==,,~~~~~~~~~~~~~~~~~~~#
#~~~~~,,==,,~~~~~~~~~~~~~~~~~~~#
#~~~~~,,==,,~~~~~~~~~~~~~~~~~~~#
#~~~~~,,==,,~~~~~~~~~~~~~~~~~~~#
#~~~~~,,==,,~~~~~~~~~~~~~~~~~~~#
#~~~~~,,==,,~~~~~~~~~~~~~~~~~~~#
########==######################
`},
	15: {Name: "Orange Grove", Subtitle: "Orchards along the old road", Theme: 4, Region: &RegionPoint{112, 158}, Landing: &RegionPoint{10, 17},
		layout: `
##########==############
#......*..==...........#
#*........==...........#
#.P.P.P.P.==.""""""""".#
#.........==.""""""""".#
#.........==.""""""""".#
#.P.P.P.P.==.""""""""".#
#*........==.""""""""".#
#.........==.""""""""".#
#.P.P.P.P.==.*.........#
#*......*.==......*....#
#...*.....==....*....*.#
#.P.P.P.P.==.....*.....#
#...*.....==.*.........#
#.........==...........#
#.**......==...........#
#.""""""..==...........#
#.""""""..=======......#
#.""""""..=======......#
#.......*......==......#
#..............==."""".#
#.P.P.P.P.P.P..==."""".#
#...*..........==."""".#
#..............==."""".#
#.P.P.P.P.P.P..==."""".#
#..*.........*.==."""".#
#...........*..==."""".#
#.P.P.P.P.P.P..==."""".#
#..............==."""".#
#....*.........==......#
#.....*.**.*...==......#
###############==#######
`},
	16: {Name: "Mission Road", Subtitle: "A lane past the old mission", Region: &RegionPoint{75, 132}, Landing: &RegionPoint{12, 11},
		layout: `
################################
#..*.....P...........T..T...T..#
#.P................T.P.........#
#.........................TP...#
#..""""""".*.P............T...P#
#.."""""""....T......T*......T.#
#..""""""".................T...#
#..""""""".............T.......#
#*."""""""..T.oooo...P.........#
#...........T.oooo....*P.......#
#...............T..............#
=============......=============
-----------==......-------------
#..........==."""".==..........#
#*..*......==."""".==..........#
#..""""""..==."""".==."""""""..#
#*.""""""..==......==."""""""..#
#..""""""..==========."""""""..#
#.P""""""..==========."""""""..#
#..""""""............."""""""..#
#..............*..........*P...#
#....*..........PP....T........#
#......T..............*.P......#
################################
`},
	17: {Name: "Ridge Trail", Subtitle: "Rocky ledges into the hills", Theme: 5, Backdrop: 3, Region: &RegionPoint{112, 102}, Landing: &RegionPoint{12, 18},
		layout: `
##############==########
#..........T..==.......#
#..........TT.==..T....#
#.............==..**.T.#
#oooo...*T.*..==..*....#
#.............==.......#
#.....==========.......#
#.....==========......T#
#.....==.............T.#
#.""".==..T...*...*....#
#.""".==.oooooooooooooo#
#.""".==.T..T...T......#
#.""".==..""""""""""...#
#.""".==..""""""""""...#
#.""".==..""""""""""...#
#*""".==..""""""""""...#
#.""".==.*.............#
#...T.==...............#
#.....==============...#
#.....==============...#
#.................==...#
#..........*....*.==...#
#....T...T........==...#
#ooooooooooooooo..==...#
#*T....*........*.==...#
#.T...T.""""""""".==...#
#..T..T.""""""""".==...#
#.*.....""""""""".==...#
#T......""""""""".==...#
#.*...............==...#
#...T.*...........==...#
##################==####
`},
	18: {Name: "Cypress Trail", Subtitle: "A boardwalk through the swamp", Theme: 3, Backdrop: 2, Region: &RegionPoint{186, 102}, Landing: &RegionPoint{18, 17},
		layout: `
##############==########
#...*.........==.T.....#
#.............==.......#
#.~~~~~~~~~*..==.......#
#.~~~~~~~~~...==...*...#
#.~~~~~~~~~.T.==.T.....#
#.~~~~~~~~~...==.......#
#.....T.TT..*.======...#
#....T........======...#
#T""""""""".......==...#
#.""""""""".....T.==.T.#
#T""""""""".......==...#
#.""""""""".......==...#
#."""""""""~~~~~~.==...#
#."""""""""~~~~~~.==...#
#..........~~~~~~.==..T#
#..T.........*....==.T.#
#*................==...#
#.~~~~~~~T""""""".==..T#
#.~~~~~~~.""""""".==...#
#.~~~~~~~*""""""".==...#
#.~~~~~~~.""""""".==...#
#.~~~~~~~.""""""".==.T.#
#.~~~~~~~.""""""".==...#
#.........""""""".==...#
#.T.....*...*.....==...#
#..""""""""""""...==..*#
#..""""""""""""...==...#
#..""""""""""""...==...#
#*................==.TT#
#........T........==...#
##################==####
`},
	19: {Name: "Old Spanish Trail", Subtitle: "The old wagon road east", Theme: 5, Backdrop: 3, Region: &RegionPoint{149, 72}, Landing: &RegionPoint{20, 11},
		layout: `
################################
#....T.........................#
#.oooo.....T.........**.......T#
#..T...TT......T........oooooo.#
#*.............**..T*.....TT...#
#....*........................T#
#T.....==============...T...T..#
#..T...==============.......T..#
#......==..........==..........#
#...T..==."""""""".==....**....#
#......==."""""""".==..........#
=========."""""""".=============
-------==."""""""".-------------
#........."""""""".............#
#.....T..."""""""".T..T.T......#
#T"""""""""......*...."""""""".#
#."""""""""..........."""""""".#
#.""""""""".T...T..T.."""""""".#
#."""""""""..........."""""""".#
#*"""""""""......TT..."""""""".#
#......T.......................#
#.........*...*.....T..T..T....#
#.........T....T.....*.......T.#
################################
`},
	20: {Name: "Alpine Pass", Subtitle: "A climb through snow above the tree line", Theme: 8, Backdrop: 3, Region: &RegionPoint{112, 46}, Landing: &RegionPoint{12, 14},
		layout: `
##############==########
#...TT*...T...==.......#
#.......T.....==......T#
#.............==.T...T.#
#...============....T..#
#T..============..T....#
#T..==.................#
#.T.==....T...T..*.....#
#...==.Tooooooooooooooo#
#...==.T"""""".........#
#...==.*""""""......T*.#
#...==..""""""..T.T..*T#
#.T.==.................#
#...==============..T..#
#...==============.....#
#...............==.....#
#..........*....==.T...#
#ooooooooooooo*.==...*.#
#...............==.....#
#"""""".........==.....#
#"""""".==========.....#
#"""""".==========.....#
#"""""".==.............#
#"""""".==.............#
#..T....==..T.........*#
#T...*..==.oooooooooooo#
#TT.....==..""""""""".T#
#.T.....==.."""""""""..#
#.......==.."""""""""T.#
#.*..T..==.."""""""""..#
#...TT..==.............#
########==##############
`},
	21: {Name: "Lantern Cove", Subtitle: "A hidden beach below the causeway", Theme: 1, Backdrop: 1, Region: &RegionPoint{206, 190}, Landing: &RegionPoint{12, 8},
		NPCs: []NPC{
			{16, 10, 43, "Beachcomber Wren", "guide", "Hardly anyone finds this cove. Wild monsters hide in the beach grass."},
		},
		layout: `
###########==###########
#P.........==..........#
#.......P..==..........#
#......PP..==..........#
#..P.......==..........#
#*.P.......==..""""""..#
#....*.....==..""""""..#
#oo........==..""""""..#
#,,,,,,,,,,==,,,,,,,,,,#
#,,""""",,,,,,,,,,,,oo,#
#,,""""",,,,,,,,,,,,,,,#
#,,""""",,,,,,,,,,,,,,,#
#,,,,,,,,,,,,,,,,,,,,,,#
#~~~~~~~~~~~~~~~~~~~~~~#
#~~~~~~~~~~~~~~~~~~~~~~#
#~~~~~~~~~~~~~~~~~~~~~~#
#~~~~~~~~~~~~~~~~~~~~~~#
########################
`},
	22: {Name: "Electric Gym", Subtitle: "Carmel's boardwalk in a storm", Theme: 1, Backdrop: 1,
		NPCs: []NPC{
			{7, 8, 12, "Boardwalk Runner", "trainer", "Keep your footing when the sparks start flying."},
			{8, 4, 18, "Riley Crane", "trainer", "The coast teaches you to read every current. Let's battle."},
		},
		layout: `
#################
#_______________#
#_______________#
#_w__wwwwwww__w_#
#____wwwwwww____#
#____wwwwwww____#
#____wwwwwww____#
#____wwwwwww____#
#_w__wwwwwww__w_#
#____wwwwwww____#
#____wwwwwww____#
#____wwwwwww____#
#_______________#
#_______________#
########D########
`},
	23: {Name: "Flying Gym", Subtitle: "Sierra Vista's highland aerie", Theme: 5, Backdrop: 3,
		NPCs: []NPC{
			{7, 8, 13, "Aerie Guide", "trainer", "Watch the wind! Our birds know every current in these canyons."},
			{8, 4, 19, "Rafe Calder", "trainer", "The thermals are rising. Show me how high your team can soar!"},
		},
		layout: `
#################
#_______________#
#_______________#
#_f__fffffff__f_#
#____fffffff____#
#____fffffff____#
#____fffffff____#
#____fffffff____#
#_f__fffffff__f_#
#____fffffff____#
#____fffffff____#
#____fffffff____#
#_______________#
#_______________#
########D########
`},
	24: {Name: "Poison Gym", Subtitle: "A chamber within the old stone fort", Theme: 3, Backdrop: 2,
		NPCs: []NPC{
			{7, 8, 14, "Fort Keeper", "trainer", "Watch the old stones—and the marsh spores."},
			{8, 4, 20, "Dr. Ines Solis", "trainer", "The marsh is a living archive. Let my team show you its edge."},
		},
		layout: `
#################
#_______________#
#_______________#
#_g__ggggggg__g_#
#____ggggggg____#
#____ggggggg____#
#____ggggggg____#
#____ggggggg____#
#_g__ggggggg__g_#
#____ggggggg____#
#____ggggggg____#
#____ggggggg____#
#_______________#
#_______________#
########D########
`},
	25: {Name: "Ice Gym", Subtitle: "The Tahoe ski lodge", Theme: 8, Backdrop: 3,
		NPCs: []NPC{
			{7, 8, 15, "Lift Coach", "trainer", "Warm up before you head for the summit."},
			{8, 4, 21, "Mara North", "trainer", "The mountain rewards patience. Ready for the climb?"},
		},
		layout: `
#################
#_______________#
#_______________#
#_w__wwwwwww__w_#
#____wwwwwww____#
#____wwwwwww____#
#____wwwwwww____#
#____wwwwwww____#
#_w__wwwwwww__w_#
#____wwwwwww____#
#____wwwwwww____#
#____wwwwwww____#
#_______________#
#_______________#
########D########
`},
	26: {Name: "Castillo de San Marcos", Subtitle: "Courtyards, corridors and the old watch", Theme: 3, Backdrop: 2,
		NPCs: []NPC{
			{4, 3, 10, "Courtyard Guide", "trainer", "The fort has stood through many storms. Keep your eyes on the old corridors."},
			{12, 11, 11, "Watchman", "trainer", "The marsh trails end here. Show me how you've prepared."},
		},
		layout: `
#################
#_______________#
#_______#_______#
#_______________#
########.########
#_____....._____#
#_____.*..*_____#
D_______________D
#_______________#
#_______________#
########.########
#_______________#
#_______________#
#################
`},
	27: {Name: "Tahoe Ski Lodge", Subtitle: "Timber, trail maps and a warm welcome", Theme: 8, Backdrop: 3,
		NPCs: []NPC{
			{12, 11, 11, "Ski Patroller", "trainer", "The snow is deep above the lodge. Take a practice run with me."},
		},
		layout: `
#################
#_______________#
#_______#_______#
#_______________#
########.########
#_______________#
#_______________#
D_______________D
#_______________#
#_______________#
########.########
#_______________#
#_______________#
#################
`},
})

func buildWorld(maps []Map) []Map {
	for id := range maps {
		m := &maps[id]
		rows := strings.Split(strings.Trim(m.layout, "\n"), "\n")
		m.H, m.W = len(rows), len(rows[0])
		m.Tiles = make([]int, 0, m.W*m.H)
		for _, row := range rows {
			if len(row) != m.W {
				panic(fmt.Sprintf("map %d: ragged layout", id))
			}
			for _, r := range row {
				t := strings.IndexRune(tileRunes, r)
				if t < 0 {
					panic(fmt.Sprintf("map %d: unknown tile %q", id, r))
				}
				m.Tiles = append(m.Tiles, t)
			}
		}
		m.Covered = m.covered(id)
	}
	for _, l := range links {
		a, b := opening(maps[l.A], l.Side), opening(maps[l.B], 3-l.Side)
		if len(a) == 0 || len(a) != len(b) {
			panic(fmt.Sprintf("link %d-%d: openings %v and %v differ", l.A, l.B, a, b))
		}
		for i := range a {
			maps[l.A].Exits = append(maps[l.A].Exits, Exit{a[i].X, a[i].Y, Pos{l.B, b[i].X - DX[3-l.Side], b[i].Y - DY[3-l.Side]}})
			maps[l.B].Exits = append(maps[l.B].Exits, Exit{b[i].X, b[i].Y, Pos{l.A, a[i].X - DX[l.Side], a[i].Y - DY[l.Side]}})
		}
	}
	for _, d := range doorways {
		maps[d.A.Map].Exits = append(maps[d.A.Map].Exits, Exit{d.A.X, d.A.Y, doorstep(maps[d.B.Map], d.B)})
		maps[d.B.Map].Exits = append(maps[d.B.Map].Exits, Exit{d.B.X, d.B.Y, doorstep(maps[d.A.Map], d.A)})
	}
	return maps
}

// opening returns the passable non-door tiles on m's side border, which must form one run.
func opening(m Map, side int) []Pos {
	var run []Pos
	n := m.W
	if side == West || side == East {
		n = m.H
	}
	gap := false
	for i := 1; i < n-1; i++ {
		x, y := i, 0
		switch side {
		case South:
			y = m.H - 1
		case West:
			x, y = 0, i
		case East:
			x, y = m.W-1, i
		}
		if t := m.Tile(x, y); t == Door || !m.Passable(x, y) {
			gap = len(run) > 0
			continue
		}
		if gap {
			panic(fmt.Sprintf("map %s: side %d has more than one opening", m.Name, side))
		}
		run = append(run, Pos{X: x, Y: y})
	}
	return run
}

func doorstep(m Map, door Pos) Pos {
	var out []Pos
	for dir := range DX {
		x, y := door.X+DX[dir], door.Y+DY[dir]
		if m.Tile(x, y) != Door && m.Passable(x, y) {
			out = append(out, Pos{door.Map, x, y})
		}
	}
	if m.Tile(door.X, door.Y) != Door || len(out) != 1 {
		panic(fmt.Sprintf("map %s: door %v needs exactly one doorstep", m.Name, door))
	}
	return out[0]
}

// Directions describes where the roads out of map id lead, for signposts.
func Directions(id int) string {
	names := [...]string{South: "south", West: "west", East: "east", North: "north"}
	var parts []string
	for _, side := range [...]int{North, East, South, West} {
		for _, l := range links {
			if l.A == id && l.Side == side {
				parts = append(parts, names[side]+" to "+World[l.B].Name)
			} else if l.B == id && 3-l.Side == side {
				parts = append(parts, names[side]+" to "+World[l.A].Name)
			}
		}
	}
	switch len(parts) {
	case 0:
		return ""
	case 1:
		return "The road leads " + parts[0] + "."
	}
	return "Roads lead " + strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1] + "."
}

// Arrivals lists the tiles where travellers enter map id: the start, if it is on id, and
// the landing tile of every exit leading there.
func Arrivals(id int) []Pos {
	var out []Pos
	if Start.Map == id {
		out = append(out, Start)
	}
	for _, m := range World {
		for _, e := range m.Exits {
			if e.To.Map == id {
				out = append(out, e.To)
			}
		}
	}
	return out
}

// Standable reports whether a player can rest at x, y on map id: a passable tile that is
// not an exit and can be walked to from where travellers arrive.
func Standable(id int) func(x, y int) bool {
	m := World[id]
	exit := make([]bool, m.W*m.H)
	for _, e := range m.Exits {
		exit[e.Y*m.W+e.X] = true
	}
	seen := make([]bool, m.W*m.H)
	queue := Arrivals(id)
	for _, p := range queue {
		seen[p.Y*m.W+p.X] = true
	}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		for dir := range DX {
			x, y := p.X+DX[dir], p.Y+DY[dir]
			if m.Passable(x, y) && !exit[y*m.W+x] && !seen[y*m.W+x] {
				seen[y*m.W+x] = true
				queue = append(queue, Pos{id, x, y})
			}
		}
	}
	return func(x, y int) bool {
		return x >= 0 && y >= 0 && x < m.W && y < m.H && seen[y*m.W+x] && m.Passable(x, y)
	}
}

// Relocate moves a saved position that the current layouts no longer allow (out of bounds,
// inside scenery, on an exit or walled off) to the nearest tile where a player can stand on
// the same map. Unknown maps fall back to Start. Saved positions are loaded through it so
// that layout changes never strand a player.
func Relocate(p Pos) Pos {
	if p.Map < 0 || p.Map >= len(World) {
		return Start
	}
	m, ok := World[p.Map], Standable(p.Map)
	if ok(p.X, p.Y) {
		return p
	}
	from := Pos{p.Map, max(0, min(p.X, m.W-1)), max(0, min(p.Y, m.H-1))}
	seen := map[Pos]bool{from: true}
	for queue := []Pos{from}; len(queue) > 0; queue = queue[1:] {
		q := queue[0]
		if ok(q.X, q.Y) {
			return q
		}
		for dir := range DX {
			n := Pos{p.Map, q.X + DX[dir], q.Y + DY[dir]}
			if n.X >= 0 && n.Y >= 0 && n.X < m.W && n.Y < m.H && !seen[n] {
				seen[n] = true
				queue = append(queue, n)
			}
		}
	}
	return Arrivals(p.Map)[0]
}
