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
//	:  Path      %  Plaza     b  Deck      n  Bench     l  Lamp      u  Fountain  c  Crate
//	m  Stall     h  Rail      M  Statue    t  Table     B  Boat      v  Planter   H  Hedge
//
// Path is a dirt or sand footpath, Plaza paving and Deck a boardwalk or pier, all walkable.
// The rest of the second row are authored decorations; see Decor in props.go for how wider
// pieces (benches, fountains, crates, stalls, tables and boats) span their tiles. Hedge is a clipped
// hedge row, where Fence draws a loose line of shrubs.
//
// Exits are never written into layouts: they are derived from links and doorways below.
const tileRunes = `.=,~"PTFRWD+_#fwgSo*-:%bnlucmhMtBvH`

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
	{Pos{2, 26, 8}, Pos{7, 8, 14}},
	{Pos{4, 26, 7}, Pos{8, 8, 14}},
	{Pos{6, 25, 7}, Pos{9, 8, 14}},
	{Pos{10, 6, 18}, Pos{22, 8, 14}},
	{Pos{11, 26, 7}, Pos{23, 8, 14}},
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
			{23, 21, 44, "Fisher Nell", "local", "Mackerel run past the end of this pier every evening. Cast toward the boat and keep your line tight."},
			{12, 3, 45, "Gardener Pim", "local", "I plant the town garden fresh every spring. The salt air keeps the daisies short but stubborn."},
			{16, 19, 46, "Kai", "local", "Water's warm today! Follow the sand west and it turns into the Sunline dunes."},
		},
		layout: `
####################==##########
#TPT.T*.P..T.nnT.P.T==.T......T#
#P..*.*..:::::::::::==..*....*P#
#T........::.**.**.l==lS......T#
#P.T......::.......*==..*.RRRRR#
#.T.......::......l%%%%l..RRRRR#
#*..RRRRRR::....v%%%%%%%v.WWWWW#
#..TRRRRRR::RRRR%%%%uu%%%.WWWWW#
#P..WWWWWW::RRRRnn%%uu%%nnWWWWW#
#..*WWWWWW::WWWW%%%%%%%%%.**:**#
#.*.v%%%%v::%%%%%%%%%%%%%lhh:hh#
================================
--------------------------------
#.P..*..*..*..::..*.P....*..P..#
#P.....*.....*::.*..tt...*..*.P#
#P....T*....*.::l.nn..l...nn..l#
#.RRRRP.RRRR..bbbbbbbbbbbbbbbbb#
#.RRRR..RRRR,,,,,,,,,,bbb,,,,,,#
#,WWWW,,WWWW,,,,,,,,,,bbb,,,,,,#
#,,,,,,,,,,,,,,,,,,,,,bbb,,,,,,#
#,,,,,,~~~~~~,,,,,,,,,bbb,,,,~~#
#,,,~~~~~~~~~~~~~~~~~~bbb~BBB~~#
#~~~~~~~~~~~~~~~~~~~~~bbb~~~~~~#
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
	2: {Name: "Key Largo", Subtitle: "Harbor of the Water Gym", Theme: 2, Region: &RegionPoint{186, 132}, Landing: &RegionPoint{10, 12},
		NPCs: []NPC{
			{4, 8, 22, "Nurse Coral", "heal", "Salt spray is rough on a team. Your party and moves are fully restored."},
			{17, 8, 23, "Clerk Marlin", "shop", "Fresh off the boat! Stock up before the Water Gym."},
			{22, 10, 24, "Skipper Wade", "guide", "Ahoy! The Water Gym sits out on the lagoon. Follow the boardwalk east to its doors. The causeway south is Overseas Road, and Cypress Trail heads north."},
			{28, 10, 47, "Dockhand Rafe", "local", "Every crate on this boardwalk came in by boat. Mind the planks by the gym; they get slick at high tide."},
			{7, 17, 48, "Marisa", "local", "You can see straight to the sand down there. Best snorkeling on the whole coast."},
		},
		layout: `
####################::##########
#P.P.*..P..*..P..P..::.~~~~~~~~#
#.*..P....P..*..*...::P~~~~~~~~#
#T.....*.....P......::.~~~~~~~~#
#.RRRRR..*.....RRRR.::.~RRRRRR~#
#.RRRRR..RRRR.PRRRR.::P~RRRRRR~#
#.WWWWW..RRRR..WWWW.::.~WWWWWW~#
#.WWWWW..WWWW..WWWW.::.~WWWWWW~#
#.v%%%v..*:**..%%%%%%%.~WWDWWW~#
#P.%%%.P..:....%%%%%%%bbbbbbbbb#
#P..:....h:hhS.l%%%%%lbbbbbbbbb#
================%%%%%%bb~BBB~~~#
----------------%mm%mm~b~~~~~~~#
#,,P,,,,,P,,,,==%mm%mm~b~~~~~~~#
#,,,,,bbb,,,,,==bbbccbbb~~~~~~~#
#~,,,,bbb,,,,~==~~~~~~~~~~~~~~~#
#~~~,,bbb,,~~~==~~~~~~~~~~~~~~~#
#~~~~~bbb~~~~~==~~~~~~~~~~~~~~~#
#~~~~~bbbBBB~~==~~~~~~~~~~~~~~~#
#~~~~~bbb~~~~~==~~~~~~BBB~~~~~~#
#~BBB~bbb~~~~~==~~~~~~~~~~~~~~~#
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
	4: {Name: "Palmetto", Subtitle: "Home of the Grass Gym", Theme: 4, Region: &RegionPoint{112, 132}, Landing: &RegionPoint{17, 12},
		NPCs: []NPC{
			{4, 7, 25, "Nurse Fern", "heal", "Grass stains and scrapes, all patched up. Your party and moves are fully restored."},
			{5, 18, 26, "Clerk Basil", "shop", "Pick up a few snares; the grass around here is full of surprises."},
			{28, 10, 27, "Grower Ivy", "guide", "Mind the topiary on your way in. The Grass Gym is the tall green hall behind me; Sawgrass lies east, the Ridge Trail north."},
			{11, 14, 49, "Old Rowan", "local", "These oaks were saplings when I was a boy. Nowhere in Palmetto is cooler on a summer afternoon."},
			{13, 3, 50, "Posy", "local", "Everyone in town tends a row in the garden. Mine are the purple ones!"},
		},
		layout: `
####################::##########
#T......TTTT.TTTTT.T::.T.......#
#.......*HHH.HHHH*.T::T........#
#.RRRRR*.H******H...::..RRRRRRR#
#.RRRRR..H**:***H*T.::..RRRRRRR#
#.WWWWWv.H*:::**H...::T.RRRRRRR#
#.WWWWW..HHH:HHHH.T.::..WWWWWWW#
#T...........v%%%%%%v:..WWDWWWW#
#..::::....l%%%%%%%%%%lH.v:v...#
#....::::::%v%%%uu%%%v%H..:..P.#
#..::::::::%%%%%uu%%%%%S..:...T#
:::::::....%%%%%%%%%%%%:::::::::
::::........nn%%%%%nn%.:::::::::
#T.*.....T...S::*h**hh*.*......#
#P.......tt.T.::.......*.......#
#..RRRRT......::...............#
#T.RRRR..tt...::**......RRRRRT.#
#..WWWWT...T..::hhRRRR..RRRRR*.#
#T**v.........::..RRRRv.WWWWW.T#
#...::::::::::::..WWWW..WWWWW..#
#T..::::::::::::::::::::::::...#
#PT*.......*..::.hhhhhh..*..*v.#
#T*.*......**.::*..*.*.*.*..*T.#
##############::################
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
	6: {Name: "Mesa Vista", Subtitle: "Home of the Fire Gym", Theme: 6, Region: &RegionPoint{38, 72}, Landing: &RegionPoint{15, 13},
		NPCs: []NPC{
			{5, 9, 28, "Nurse Rosa", "heal", "Drink some water; the mesa sun is no joke. Your party and moves are fully restored."},
			{13, 7, 29, "Clerk Tomas", "shop", "Tonics keep cool in the shade back here. Take what you need."},
			{23, 10, 30, "Prospector Jay", "guide", "Struck it lucky yet? The Fire Gym is the arched hall up the steps; the trail east climbs to Sierra Vista."},
			{10, 10, 51, "Trader Lupe", "local", "Fresh water, dried chiles and pottery fired right here on the mesa. Shade's free."},
			{25, 21, 52, "Old Teo", "local", "From this rail you can see the canyon all the way to Red Grade. Best at sunset, when the rock glows."},
		},
		layout: `
################################
#oooooooooooooooooooooooooooooo#
#ooo.T..oo.........oo.........o#
#o..........T.....T...RRRRRRRT.#
#T......T...RRRRT..o..RRRRRRRT.#
#..RRRRR....RRRR.*....WWWWWWW..#
#P.RRRRRv...WWWW..T...WWWWWWWo.#
#..WWWWWT..%%%%%%%%%..WWWDWWWT.#
#.*WWWWW..mm%%%%%%%mm%.v.:vvo.T#
#...:::::lmm%%%%%%%mml...:.S...#
#oo.:::::%%%%%uu%%%%%%...:..*..#
#o.....cc%%%%%uu%%%%%%::::::::::
#T.*......%cc%%%%%nn%:::::::::::
#.......T...%%%%%%%...*.T..*...#
#..RRRR..T..*.::T.o...........T#
#T.RRRRc......::....RRR..RRRRR.#
#..WWWWcc.o.T.::.cc.RRRv.RRRRRo#
#o*...........::....WWW..WWWWWT#
#...::::::::::::.......T.WWWWW.#
#...:::::::::::::::::::::::::.T#
#,,,,,,,o,o...:::::::::::::::..#
#,,,,,,,,,,,,o::*......nn..nn.T#
#o,,,,,,,,,,,.::....hhhhhhhhhhh#
##############::################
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
			{26, 6, 31, "Nurse Pearl", "heal", "Rest a while and listen to the cypress. Your party and moves are fully restored."},
			{16, 6, 32, "Clerk Otto", "shop", "Everything a rider needs, sorted the same way since I opened."},
			{7, 6, 33, "Painter Lark", "guide", "The light on this point is perfect for painting. The Electric Gym is the pavilion on the boardwalk. Sunline's beach is just south, Mission Road winds east to Palmetto and Red Grade climbs north to Mesa Vista."},
			{11, 16, 15, "Mica", "trainer", "Storm clouds roll in off the bay and the gym crackles. Show me your best."},
			{6, 20, 53, "Surfer Coby", "local", "The swell wraps around the point every afternoon. White sand, cold water, no complaints."},
			{21, 18, 54, "Barista Juno", "local", "Every cottage on this lane has a name instead of a number. Ours is Cypress Cup; take a seat on the patio."},
		},
		layout: `
####################::##########
#~~ooT.....T.T...T.F::F......T.#
#~~oT.RRRR..T.......::.RRRRRR.T#
#~~ooTRRRR..F.RRRRR.::.RRRRRR*.#
#~~oo.WWWW..F.RRRRR.::.WWWWWWT.#
#~~,oT.:..**.*WWWWW*::*WWWWWW..#
#~~,h:::......::::::::%%%%%%%..#
#~~,h:::..RRRR..%%%%%%%%%%%%l.T#
#~~,hnn:..RRRR.l%%v%uu%v%%%%%*.#
#~~,,,,:..WWWW.%%%%%uu%%%%%%..T#
#~~~,,,::::::::v*%%%%%%%nn%%v.*#
#~~~,,,:,:::::::::::::::::::::::
#~~~,,,,,:::::::::::::::::::::::
#~~~,,,,,S,...::.F*...F.*....F.#
#~~~,,,,,,,,F.::F..........*...#
#~~RRRRRR,,...::FRRRRR........T#
#~~RRRRRR,,...::FRRRRR.RRRR..T.#
#~~WWWWWW,,...::.WWWWW.RRRR....#
#~~WWWDWW,,...::%%%%%%vWWWWRRRR#
#~~,bbbbbbbbb:::%tt%tt%::::RRRR#
#~~~,,,,bb,,,,::v%%%%%%HHH:WWWW#
#~~~BBB~bb,,F,::.......***:WWWW#
#~~~~~~~bb~F,,::.F.F*.....::::.#
##############::################
`},
	11: {Name: "Sierra Vista", Subtitle: "Terraces and overlooks beneath the Flying Gym", Theme: 10, Backdrop: 3, Region: &RegionPoint{112, 72}, Landing: &RegionPoint{16, 12},
		NPCs: []NPC{
			{5, 8, 34, "Nurse Sage", "heal", "Thin air wears a team down. Your party and moves are fully restored."},
			{12, 8, 35, "Clerk Reyes", "shop", "Heading up the pass? Pack extra tonics; the cold bites."},
			{19, 8, 36, "Hiker Quinn", "guide", "Lace up those boots. The Flying Gym is the aerie on the high terrace. Alpine Pass climbs north to Tahoe, Ridge Trail drops south to Palmetto, the Old Spanish Trail heads east and Mesa Vista lies west."},
			{8, 20, 16, "Quarry Hand", "trainer", "These ledges were cut by hand, one block at a time. Let's see how your team handles them."},
			{26, 18, 55, "Glider Pilot Nadia", "local", "On a clear morning you can see three ranges from this rail. The updrafts off the ledge are why the Flying Gym nests up here."},
			{17, 10, 56, "Old Fermin", "local", "My grandfather carved that hawk in the square. Folks say it watches over riders heading up the pass."},
		},
		layout: `
####################::##########
#.T.................::........T#
#..............T..T.::.RRRRRRR.#
#..RRRRR.F..........::.RRRRRRR.#
#T.RRRRR..RRRR..*.*.::*RRRRRRRF#
#..WWWWW..RRRR.*.*.*::.WWWWWWWF#
#.*WWWWW**WWWWF.nn..::*WWWWWWWF#
#.v::::::::::::::::v::.WWWDWWW.#
#T..::**..**.ooo....::l%%%%%%%l#
#...::...FF.lv%%M%vl::%M%%%%%%M#
#ooo::oooooo%%%%%%%%::oo..ooooo#
::::::::::::%%%%%%%%::::::::::::
::::::::::::%%%%%%%%::::::::::::
#..FF.F.FF..ln::%nnl..F.*.F.*..#
#oooooo.oooooo::oooooooooooooo.#
#......RRRRR..::..............h#
#.RRRR.RRRRR..::.RRRR.l%%%%%%%h#
#.RRRR*WWWWW*.::*RRRR*%nn%%nn%h#
#.WWWW*WWWWW*.::*WWWW*%%%%%%%%h#
#.::::::::::::::::::::%%%%%%%lh#
#.............::......hhhhhhhhh#
#.HHHH.**.**.H::..c.F.ooooooooo#
#...F.F...F...::.F.F...ooooooo.#
##############::################
`},
	12: {Name: "St. Augustine", Subtitle: "Coquina streets beneath the old Castillo", Theme: 9, Backdrop: 1, Region: &RegionPoint{186, 72}, Landing: &RegionPoint{16, 12},
		NPCs: []NPC{
			{6, 8, 37, "Nurse Marisol", "heal", "Sea air and old stone; sit and rest. Your party and moves are fully restored."},
			{13, 9, 38, "Clerk Pedro", "shop", "Snares and tonics, as dependable as the Castillo's old walls."},
			{14, 12, 39, "Historian Hale", "guide", "This town is older than any map you carry. Cross the drawbridge into the Castillo; its Poison Gym lies beyond the courtyard. Cypress Trail heads south to Key Largo and the Old Spanish Trail runs west."},
			{20, 20, 17, "Marsh Keeper", "trainer", "Salt marsh on one side, the moat on the other. Ready for a match?"},
			{13, 14, 57, "Lamplighter Inez", "local", "Every dusk I light the plaza lamps, same as my abuela did. The fountain still runs from the old spring."},
			{26, 19, 58, "Fisherman Abel", "local", "The Castillo walls are coquina, shell stone. Cannonballs sank right in instead of cracking them."},
		},
		layout: `
################################
#......T....................~~~#
#...........RRRRRR~~~~~~~~~~~~~#
#RRRRR......RRRRRR~RRRRRRRRR~~~#
#RRRRR*RRRRFRRRRRR~RRRRRRRRR~~~#
#WWWWW.RRRR*WWWWWW~RRRRRRRRR~~~#
#WWWWW*WWWW.WWWWWW~RRRRRRRRR~~~#
#:::::::::::::::::~WWWWWWWWW~~~#
#hhhh..hhhhv%%%%vl~WWWWWWWWW~~~#
#hv%uu%%%vh%%%%%%F~WWWWWWWWW~~~#
#hv%uu%nnvhcc%%cc*~WWWWWWWWW~~~#
::::::::::::::::::~WWWWWDWWW~~~#
::::::::::::::::::~~~~~~b~~~~~~#
#..*.*.:%%l%M%l%%:::::::::::~~~#
#F.....:%%%uu%%%v.*.*.*.*,,o~~~#
#.RRRRR:mm%uu%%%%........,M,~~~#
#.RRRRR:mmnn%nn%vRRRR.RRRo,,B~~#
#.WWWWW:......::FRRRR*RRR,,,~~~#
#:::::::......::.WWWW*WWWbbbbb~#
#*v.v*.FRRRRR*:::::::::::,,,~~~#
#F.*.*.*RRRRR*::,,,,,,,,,,,,~~~#
#.*F*F*.WWWWW*::,,,,,,,,,,,,B~~#
#F.....F::::::::,o,,,,,,,,,o~~~#
##############::################
`},
	13: {Name: "Tahoe", Subtitle: "Log cabins on an alpine lake", Theme: 8, Backdrop: 3, Region: &RegionPoint{112, 20}, Landing: &RegionPoint{13, 12},
		NPCs: []NPC{
			{4, 11, 40, "Nurse Linnea", "heal", "Warm up by the stove. Your party and moves are fully restored."},
			{10, 12, 41, "Clerk Bjorn", "shop", "Last shop before the snow. Stock up, friend."},
			{23, 12, 42, "Ranger Tess", "guide", "Stay on marked trails up here. The Ice Gym is the big lodge out on the point. Alpine Pass is the only road down the mountain."},
			{24, 10, 14, "Lift Operator", "trainer", "Fresh tracks, cold air, and a friendly challenge?"},
			{13, 4, 59, "Skier Maren", "local", "When the lake freezes solid we skate clear across to the far pines. Until then, the dock is the best seat in town."},
			{12, 17, 60, "Woodcutter Olaf", "local", "Every cabin keeps a woodpile by the door. Up here a cold stove means a long night."},
		},
		layout: `
################################
#~~~~~~~~~~~~~~~~~~~~~~~~~~,,,,#
#~~~~~~~B~~~~bb~~~~~~~~~~~~~~,,#
#,,~~~~~~~~B~bb~~B~~~~~~~~~,,,,#
#.,,,~~~~~~~~bb~~~~~~~~,,,,,...#
#...,,,,~~~~~bb~~~~~,,,RRRRR...#
#.......,,,,,bbnn,,,,..RRRRR...#
#.RRRRR......::......*.RRRRR.T.#
#.RRRRR.RRRR.::.......*WWWWW...#
#.WWWWW.RRRR.::.cc..T..WWDWW...#
#.WWWWWlWWWWl::.......l..:...T.#
#:::::::::::::::::::::::::::::.#
#..:::.....l%%%%%%%l........o..#
#o....o.F..%%%%uu%%%.Fo........#
#..........nn%%uu%nn...o.RRRRR.#
#TRRRR.RRRR..S::...RRRR.*RRRRR.#
#.RRRR*RRRR.F.::.o.RRRRccWWWWW.#
#.WWWW*WWWW...::..*WWWW..WWWWW.#
#.::::::::::::::::::::::::::...#
#.............::...............#
#o...........o::...............#
#.............::o.......o......#
#.T.T.T.T.T.T.::.T.T.T.T.T.T.T.#
##############::################
`},
	14: {Name: "Overseas Road", Subtitle: "A causeway across the keys", Theme: 2, Backdrop: 1, Region: &RegionPoint{186, 164}, Landing: &RegionPoint{16, 11},
		layout: `
#######################::#######
#~~~~~~~~~~~~~~~~~~~~~~bb~~~~~~#
#~~~~~~~~~~~~~~~~~~~~~~bb~~~~~~#
#~~~~~~~~~~~~~B~~~~~~~,::,~~~~~#
#~~~~~~~~~~~~~~~~~~~,,,::,,~~~~#
#~~~~~~~~~~~~~~~~~~,,P,::"",,~~#
#~~~~~~~~~~~~~~~~~~,"",::""",~~#
#~~~~,,,,~~~~~~~~~~,""":::"",,~#
#~~~,,P,,,~~~~~~~~~,,""",:::,~~#
#~~,,"""",,~~~~,,,~~,"",,,::,~~#
#~,,"""""",~~~,,"",,~,,*,::,,~~#
:::::::::::bbbb:::::bbb::::,~~~#
:::::::::::bbbb:::::bbb:::,,~~~#
#,,,"""",::,~~,,"""",~,,,,,~~~~#
#~,,F""",::,~~~,""",,~~~~~~~~~~#
#~~,,,,,::,~~~~~,,,~~~~~~~~~~~~#
#~~~~~~,::,~~~~~~~~~~~~B~~~~~~~#
#~~~~~~~bb~~~~~~~~~~~~~~~~~~~~~#
#~~~~~~~bb~~~~~~~~~~~~~~~~~~~~~#
#~~~~~~~bb~~~B~~~~~~~~~~~~~~~~~#
#~~~~~~,::,~~~~~~~~~~~~~~~~~~~~#
#~~~~~,,::,P~~~~~~~~~~~~~~~~~~~#
#~~~~~,S::,,~~~~~~~~~~~~~~~~~~~#
########::######################
`},
	15: {Name: "Orange Grove", Subtitle: "Orchards along the old road", Theme: 4, Region: &RegionPoint{112, 158}, Landing: &RegionPoint{10, 17},
		layout: `
##########::############
#..*.....*::....*.....*#
#.T..T....::..T...T....#
#.""""""..::..""""""".*#
#.""""""".::.."""""""..#
#.."""""".::...""""""..#
#.T..T..T.::.T...T..T..#
#.........::...........#
#*..*.....::.......*...#
#..T..T...::::::.T...T.#
#.....*...:::::::......#
#.""""".......*::......#
#."""""""...mm.::."""".#
#.""""""....mm.::."""""#
#..T..T..*..cc.::."""""#
#.............S::..""".#
#.""""""".....:::......#
#."""""""".::::::..T...#
#..""""""".::::*.......#
#..T...T...::.....*..*.#
#..........::......""".#
#*...*.....::....."""".#
#.""""""...:::...""""".#
#."""""""...:::..""""".#
#..""""""....::::.""""*#
#.T...T...T....::......#
#..............::.T..T.#
#..*.*..nn.....::......#
#...T....T.....::..*...#
#."""""".....::::..""""#
#*"""""".....*::::*...*#
###############::#######
`},
	16: {Name: "Mission Road", Subtitle: "A lane past the old mission", Region: &RegionPoint{75, 132}, Landing: &RegionPoint{12, 11},
		layout: `
################################
#..*..T...T..T....T...T..T..*..#
#.T......*.....F.......*....T..#
#...""""""....l%%%%%%%%l..T....#
#..""""""""...%%%M%%M%%%.......#
#.."""""""....%%%%uu%%%%.."""".#
#..."""""".*..%n%%uu%%n%.""""""#
#....""""....v%%%%%%%%%%v""""""#
#*...........hhhh%%%%hhhh."""".#
#...T...*.........::...........#
#........S::::::::::::::.......#
::::::::::::.......*...:::::::::
:::::::::::...F..........:::::::
#....."""""......."""""""......#
#*...""""""".....""""""""".....#
#...""""""""..*..""""""""".....F
#..."""""""".....""""""""".....#
#....""""""......."""""""..*...#
#...T.....nn..o..........T.....#
#.......*.....oo..""""".....T..#
#..T..""""".......""""""..*....#
#....""""""""..T...""""......T.#
#.T...""""""...*..*......T.....#
################################
`},
	17: {Name: "Ridge Trail", Subtitle: "Rocky ledges into the hills", Theme: 5, Backdrop: 3, Region: &RegionPoint{112, 102}, Landing: &RegionPoint{12, 18},
		layout: `
##############::########
#..T....T.....::..T..T.#
#.............::.......#
#.."""".....*.::.."""".#
#.""""""".....::.""""""#
#..""""""..:::::.."""".#
#ooo.....:::..*....o...#
#..ooo...::....ooooo...#
#....ooo.::.ooo........#
#.T......::.......T...T#
#..""""..:::...........#
#.""""""...::::::......#
#.""""""".....*.::..*..#
#..""""".........::....#
#....*.......oo..::.o..#
#ooooooo..oooo...::.ooo#
#.......oo......::.....#
#..T........S.:::......#
#......:::::::::...T...#
#....:::...............#
#...::...""""""""".....#
#...::..""""""""""".T..#
#.T.::...""""""""".....#
#...:::....*.....o.....#
#....:::::....oooo.....#
#oooo....::::....oooooo#
#...ooo.....::::.......#
#.""""..*......::......#
#.""""""........::..*..#
#..""""".T.......::....#
#.*............*..::.T.#
##################::####
`},
	18: {Name: "Cypress Trail", Subtitle: "A boardwalk through the swamp", Theme: 3, Backdrop: 2, Region: &RegionPoint{186, 102}, Landing: &RegionPoint{15, 15},
		layout: `
##############::########
#..T..*.......::...T...#
#.""""""".....::.......#
#.""""""""..~~bb~~..T..#
#..""""""..~~~bb~~~....#
#....T....~~~~bb~~~~...#
#..~~~~~~~~~~~bb~~~~~..#
#.~~~~~~~bbbbbbb~~~~...#
#.~~~~~~~bb~~~~~~~"""".#
#..~~~~~~bb~~~~~.""""""#
#...~~~~.::......""""".#
#.T......::.......""""T#
#.""""...::..T.........#
#.""""""..::....*....T.#
#..""""""..::::........#
#....*........::.......#
#..T..~~~~~~~~bb~~~~...#
#....~~~~~~~~~bb~~~~~..#
#...~~~~~~~~~~bbbbbbb..#
#...~~~~~~~~~~~~~~~bb..#
#*...~~~~~~~~~~~~~~bb..#
#..""""""..~~~~~..::...#
#.""""""""........::...#
#..""""""".T......::.T.#
#.....T..........::....#
#.T.............::.....#
#..""""""""""..::......#
#.""""""""""""..::.....#
#..""""""""""....::....#
#*................::.T.#
#........T........::...#
##################::####
`},
	19: {Name: "Old Spanish Trail", Subtitle: "The old wagon road east", Theme: 5, Backdrop: 3, Region: &RegionPoint{149, 72}, Landing: &RegionPoint{10, 11},
		layout: `
################################
#.T.....T.......T......T....T..#
#.oo.......""""".....**....oo..#
#..T.....""""""""".........""".#
#*......"""""""""".....T.""""""#
#....T....""""""...*.....""""".#
#..""""".......oo.........""".T#
#.""""""".....oooo...*.........#
#..""""".......oo..........*...#
#.........:::::::::::::........#
#...*....::...........::.......#
::::::::::...%%%%%%%%..:::::::::
::::::::.....%uu%M%cc%...:::::::
#......*.....%uu%%%%%%.......*.#
#..F.........l%%nn%%%l..F......#
#."""""""..""""""""......."""".#
#.""""""""""""""""""""..T."""""#
#..""""""".."""""""""..."""""".#
#....""".....""""".....*.."""".#
#.........*..........S.........#
#*..T....ooo......T.......*....#
#.......oo...T.......T.....oo..#
#..T...........*.........T.....#
################################
`},
	20: {Name: "Alpine Pass", Subtitle: "A climb through snow above the tree line", Theme: 8, Backdrop: 3, Region: &RegionPoint{112, 46}, Landing: &RegionPoint{12, 14},
		layout: `
##############::########
#..T....T.....::...T...#
#.............::.......#
#.T.""""".....::..T....#
#..""""""".....::......#
#...""""".......::...T.#
#T.............::......#
#....oooo....:::....T..#
#..T.....:::::.........#
#.......::.......""""".#
#......::.....F."""""".#
#.T....::.......""""""T#
#oooo..::..oooooo......#
#......::::............#
#.....n...:::::........#
#.*.......o...::....T..#
#.......oooo...::......#
#..T...........::...T..#
#.""""""".....::.......#
#.""""""""...::...oooo.#
#..""""""...::.........#
#..........::...""""...#
#ooooo....::...""""""..#
#.........::....""""".T#
#..T.....::............#
#.......::...T.....T...#
#..""""".::............#
#.""""""".::...oooo....#
#..""""...::...........#
#.T......::......T.....#
#...T....::..T.......T.#
########::##############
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
########_########
#_____....._____#
#_____.*..*_____#
D_______________D
#_______________#
#_______________#
########_########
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
		if err := m.checkBuildings(id); err != nil {
			panic(err)
		}
		m.Footprint = m.footprint(id)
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

// RelocateRespawn keeps a saved respawn point beside its town's nurse. A point that is no
// longer next to a nurse, as when a town is redesigned, moves in front of the map's first
// nurse, facing her; moved reports whether it changed. Points on maps without a nurse are
// only relocated like any position.
func RelocateRespawn(p Pos) (spot Pos, moved bool) {
	if p.Map < 0 || p.Map >= len(World) {
		return Start, true
	}
	ok := Standable(p.Map)
	var front *Pos
	for _, n := range World[p.Map].NPCs {
		if n.Role != "heal" {
			continue
		}
		if ok(p.X, p.Y) && (p.X-n.X)*(p.X-n.X)+(p.Y-n.Y)*(p.Y-n.Y) == 1 {
			return p, false
		}
		if front == nil {
			front = &Pos{p.Map, n.X, n.Y + 1}
		}
	}
	if front == nil {
		q := Relocate(p)
		return q, q != p
	}
	q := Relocate(*front)
	return q, q != p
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
