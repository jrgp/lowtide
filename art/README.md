# Artwork

Lowtide's overworld, characters, buildings, interiors and battle backdrops use artwork from the
[Liberated Pixel Cup](https://lpc.opengameart.org/) (LPC) community. Monster sprites
(`assets/monsters`), item icons, the Pocket Atlas map, sounds and the interface are Lowtide's
own and are drawn by `tools/assetgen`.

**Licensing is separate from the code**, which is MIT-licensed ([LICENSE](../LICENSE)). Third-party art keeps its own licenses (CC0, CC-BY,
OGA-BY and CC-BY-SA; no GPL-only art). Lowtide's prepared sheets are adaptations distributed
under CC-BY-SA 4.0. See [CREDITS.md](CREDITS.md) for every source, author, license and change,
and `licenses/` for the license texts. Players can read the credits at `/credits` or from
Settings → Account → Artwork credits.

## Layout

- `upstream/`: unmodified copies of only the upstream files Lowtide uses, with each pack's own
  `CREDITS-*.txt`. `upstream/SHA256SUMS` records their checksums.
- `upstream/ulpc/`: the Universal LPC character layers Lowtide composites, their palettes and
  `credits.json` (per-layer authors, licenses and links from the generator's sheet definitions).
- `characters.json`: each character's layers and colours, plus the idle sheet for each layer that
  has one. Index = NPC `Look`; riders use 0–5. Each town's nurse, clerk and guide has their
  own look but shares a role cue: nurses wear a white buttoned shirt with pink skirt or
  trousers, clerks navy overalls and guides a maroon cardigan.
- Character sheets are 640×256: the nine-frame walk cycle for each facing, then a breathing
  frame. It is frame 1 of the generator's idle animation when that matches the standing pose,
  otherwise the upper body lifted by one pixel.
- `../internal/game/appearances.json`: stable rider look IDs and catalog recipes. New
  variants reuse the already attributed layers and palettes from `characters.json`.
- `../internal/game/buildings.json`: each town's building specs (footprint, roof style and
  colour, wall material and door column), which `tools/assetgen/lpc.py` assembles into
  `town-<id>.png` from the roofs, walls, windows-doors and floors packs. Fort parapets are
  notched from the stone wall face.
- `rooms.png`: `tools/assetgen/rooms.py` builds one 64px row per clinic and shop interior
  (floor, back wall, counter, shelves, healing machine and bed) from the floors, walls,
  colonial siding, containers and medieval decorations packs, with each town's own materials.
- Animation sheets: `tools/assetgen/motion.py` derives `doors.png` (each door shut, ajar and
  open), `sway.png` (tall grass parting and shaking; reeds, cattails and potted flowers
  leaning) and `shore.png` (shoreline foam and open-water ripples) from the same packs.
- Derived terrain rows: snow, the turquoise lagoon and Carmel's white sand are recolours of
  LPC terrain sets; pale stone and grey mudstone are upstream terrain-v7 sets.
- Snowy bushes: Tahoe and Alpine Pass use frosted copies of the LPC trees pack's bushes, with
  the top two or three pixels of each column whitened, in place of the green ones.
- Sound effects: none. Every cue is synthesized by `tools/assetgen/sfx.py` from tones, FM
  bells and filtered noise, with no samples or third-party recordings, and is MIT-licensed
  with Lowtide's code. `manifest.json`, `CREDITS.md` and `upstream/SHA256SUMS` therefore list no
  audio. Third-party sounds would have to follow the same rules as art: vendored unmodified
  under `upstream/` with their license, recorded in `manifest.json`, CC0 preferred and never
  GPL-only, noncommercial or sampled from commercial games, and converted by `tools/assetgen`.
- `manifest.json`: the attribution manifest for tile and object packs.
- `CREDITS.md`: generated from the manifest and layer credits by `tools/assetgen/credits.py`.

## Sources

Downloaded in December 2026 from OpenGameArt.org (pack pages are linked in CREDITS.md):
`lpc-terrains.zip`, `lpc-trees.zip`, `lpc-beach-desert-v2.zip`, `rocks.zip`,
`lpc-flowers-plants-fungi-wood.zip`, `lpc-roofs-v2_0.zip`, `lpc-windows-doors-v2.zip`,
`lpc-floors.zip`, `lpc-walls.zip` and `lpc_modern_streets.zip`, plus the
[LPC] Medieval Village Decorations, [LPC] Containers and LPC Rowboat Recolor packs.

Character layers come from
[Universal-LPC-Spritesheet-Character-Generator](https://github.com/LiberatedPixelCup/Universal-LPC-Spritesheet-Character-Generator)
at the commit recorded in `characters.json`.

## Rebuilding

`make` turns these files into the game's sheets with Pillow (`tools/assetgen/lpc.py`); no network
access is needed. To change the characters, edit `CHARACTERS` in `tools/assetgen/vendor_ulpc.py`,
then refresh the vendored layers from a blobless clone of the generator:

```sh
git clone --filter=blob:none --no-checkout \
    https://github.com/LiberatedPixelCup/Universal-LPC-Spritesheet-Character-Generator.git /tmp/ulpc
python3 tools/assetgen/vendor_ulpc.py /tmp/ulpc
python3 tools/assetgen/credits.py md > art/CREDITS.md
```

`go run ./tools/scenepreview -out build/scenes` renders every map with its artwork for review.
