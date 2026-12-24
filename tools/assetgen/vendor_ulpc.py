"""Copy the Universal LPC layers Lowtide's characters use into art/upstream/ulpc.

This runs once during development, not during ordinary builds:

    git clone --filter=blob:none --no-checkout \
        https://github.com/LiberatedPixelCup/Universal-LPC-Spritesheet-Character-Generator.git ulpc
    python3 tools/assetgen/vendor_ulpc.py ulpc

It resolves each character recipe through the generator's sheet definitions, checks out only
the walk-cycle and idle sheets it needs, copies them with their palettes and credits, and writes
art/characters.json for tools/assetgen/generate.py.
"""
import json
import shutil
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
OUT = ROOT / "art" / "upstream" / "ulpc"

# Index = NPC Look (players use 0-5, chosen from their ID). Each layer is
# (sheet definition, colour), where colour is a palette or variant name.
SKIN = "body/body.json"
CHARACTERS = [
    ("Rider A", "male", "light", [("head/heads/human/heads_human_male.json", "light", "blue"), ("hair/short/hair_plain.json", "chestnut"),
                                   ("torso/shirts/shortsleeve/torso_clothes_tshirt.json", "blue"), ("legs/pants/legs_pants.json", "navy"),
                                   ("feet/shoes/feet_shoes_basic.json", "black")]),
    ("Rider B", "female", "olive", [("head/heads/human/heads_human_female.json", "olive", "brown"), ("hair/braids/hair_ponytail.json", "black"),
                                     ("torso/shirts/shortsleeve/torso_clothes_tshirt_scoop.json", "red"), ("legs/shorts/legs_shorts.json", "blue"),
                                     ("feet/shoes/feet_shoes_basic.json", "white")]),
    ("Rider C", "male", "brown", [("head/heads/human/heads_human_male.json", "brown", "brown"), ("hair/afro/hair_afro.json", "black"),
                                  ("torso/shirts/shortsleeve/torso_clothes_shortsleeve_polo.json", "green"), ("legs/pants/legs_pants.json", "tan"),
                                  ("feet/shoes/feet_shoes_basic.json", "brown")]),
    ("Rider D", "female", "light", [("head/heads/human/heads_human_female.json", "light", "green"), ("hair/bob/hair_bob.json", "blonde"),
                                     ("torso/shirts/longsleeve/torso_clothes_longsleeve2.json", "teal"), ("legs/pants/legs_pants.json", "blue"),
                                     ("feet/shoes/feet_shoes_basic.json", "gray")]),
    ("Rider E", "male", "amber", [("head/heads/human/heads_human_male.json", "amber", "brown"), ("hair/curly/hair_curly_short.json", "dark_brown"),
                                  ("torso/shirts/shortsleeve/torso_clothes_tshirt_vneck.json", "orange"), ("legs/shorts/legs_shorts.json", "gray"),
                                  ("feet/feet_sandals.json", "brown")]),
    ("Rider F", "female", "black", [("head/heads/human/heads_human_female.json", "black", "brown"), ("hair/afro/hair_natural.json", "black"),
                                     ("torso/shirts/shortsleeve/torso_clothes_tshirt.json", "yellow"), ("legs/skirts/legs_skirts_plain.json", "purple"),
                                     ("feet/shoes/feet_shoes_basic.json", "black")]),
    ("Nurse Jo", "female", "light", [("head/heads/human/heads_human_female.json", "light", "blue"), ("hair/braids/hair_bangs_bun.json", "rose"),
                                      ("torso/shirts/longsleeve/torso_clothes_longsleeve2_buttoned.json", "white"),
                                      ("legs/skirts/legs_skirt_straight.json", "pink"), ("feet/shoes/feet_shoes_basic.json", "white")]),
    ("Clerk Sol", "male", "bronze", [("head/heads/human/heads_human_male.json", "bronze", "brown"), ("hair/bald/hair_buzzcut.json", "black"),
                                      ("torso/shirts/shortsleeve/torso_clothes_shortsleeve_polo.json", "sky"),
                                      ("torso/aprons/torso_aprons_overalls.json", "navy"), ("legs/pants/legs_pants.json", "charcoal"),
                                      ("feet/shoes/feet_shoes_basic.json", "black")]),
    ("Old Gus", "male", "taupe", [("head/heads/human/heads_human_male_elderly.json", "taupe", "gray"), ("hair/bald/hair_balding.json", "gray"),
                                 ("torso/shirts/shortsleeve/torso_clothes_shortsleeve_cardigan.json", "maroon"),
                                 ("legs/pants/legs_pants.json", "tan"), ("feet/shoes/feet_shoes_basic.json", "brown"),
                                 ("headwear/accessories/glasses/facial_glasses.json", "brown")]),
    ("Dale", "male", "light", [("head/heads/human/heads_human_male.json", "light", "blue"), ("hair/short/hair_messy1.json", "blonde"),
                                ("torso/shirts/sleeveless/torso_clothes_sleeveless2_vneck.json", "sky"), ("legs/shorts/legs_shorts.json", "orange"),
                                ("feet/feet_sandals.json", "tan")]),
    ("Marsh", "male", "olive", [("head/heads/human/heads_human_male.json", "olive", "green"), ("hair/short/hair_parted.json", "dark_brown"),
                                 ("torso/shirts/longsleeve/torso_clothes_longsleeve2_buttoned.json", "forest"),
                                 ("legs/pants/legs_pants.json", "brown"), ("feet/shoes/feet_shoes_basic.json", "black"),
                                 ("headwear/coverings/bandana/hat_bandana.json", "green")]),
    ("June", "female", "amber", [("head/heads/human/heads_human_female.json", "amber", "brown"), ("hair/braids/hair_high_ponytail.json", "ginger"),
                                  ("torso/shirts/shortsleeve/torso_clothes_tshirt.json", "maroon"), ("legs/shorts/legs_shorts.json", "tan"),
                                  ("feet/shoes/feet_shoes_basic.json", "brown")]),
    ("Water Gym Trainer", "male", "brown", [("head/heads/human/heads_human_male.json", "brown", "blue"), ("hair/short/hair_plain.json", "black"),
                                             ("torso/shirts/shortsleeve/torso_clothes_tshirt.json", "navy"), ("legs/shorts/legs_shorts.json", "sky"),
                                             ("feet/feet_sandals.json", "blue")]),
    ("Grass Gym Trainer", "female", "taupe", [("head/heads/human/heads_human_female.json", "taupe", "green"), ("hair/braids/hair_ponytail.json", "chestnut"),
                                               ("torso/shirts/shortsleeve/torso_clothes_shortsleeve_polo.json", "forest"),
                                               ("legs/pants/legs_pants.json", "tan"), ("feet/shoes/feet_shoes_basic.json", "brown")]),
    ("Fire Gym Trainer", "male", "light", [("head/heads/human/heads_human_male.json", "light", "brown"), ("hair/short/hair_bedhead.json", "redhead"),
                                            ("torso/shirts/shortsleeve/torso_clothes_tshirt.json", "red"), ("legs/pants/legs_pants.json", "charcoal"),
                                            ("feet/shoes/feet_shoes_basic.json", "black")]),
    ("Captain Rio", "male", "bronze", [("head/heads/human/heads_human_male.json", "bronze", "blue"), ("hair/short/hair_swoop.json", "black"),
                                        ("hair/beards/beards_trimmed.json", "black"),
                                        ("torso/shirts/sleeveless/torso_clothes_sleeveless_striped.json", "navy"),
                                        ("legs/pants/legs_pants.json", "white"), ("feet/shoes/feet_shoes_basic.json", "navy"),
                                        ("headwear/accessories/glasses/facial_glasses_sunglasses.json", "sunglasses")]),
    ("Gardener Lee", "female", "olive", [("head/heads/human/heads_human_female.json", "olive", "green"), ("hair/braids/hair_braid.json", "dark_brown"),
                                          ("torso/shirts/longsleeve/torso_clothes_longsleeve2.json", "yellow"),
                                          ("torso/aprons/torso_aprons_overalls.json", "green"), ("legs/pants/legs_pants.json", "forest"),
                                          ("feet/shoes/feet_shoes_basic.json", "brown"), ("headwear/coverings/bandana/hat_bandana.json", "yellow")]),
    ("Chief Ash", "male", "amber", [("head/heads/human/heads_human_male.json", "amber", "orange"), ("hair/bald/hair_shorthawk.json", "red"),
                                     ("hair/beards/beards_5oclock_shadow.json", "dark_brown"),
                                     ("torso/shirts/shortsleeve/torso_clothes_tshirt.json", "black"),
                                     ("torso/vest/torso_clothes_vest.json", "red"), ("legs/pants/legs_pants.json", "charcoal"),
                                     ("feet/shoes/feet_shoes_basic.json", "black")]),
    ("Carmel Gym Leader", "female", "light", [("head/heads/human/heads_human_female.json", "light", "green"), ("hair/bob/hair_bob.json", "red"),
                                               ("torso/shirts/shortsleeve/torso_clothes_tshirt.json", "yellow"),
                                               ("legs/shorts/legs_shorts.json", "navy"), ("feet/shoes/feet_shoes_basic.json", "tan")]),
    ("Sierra Vista Gym Leader", "male", "brown", [("head/heads/human/heads_human_male.json", "brown", "brown"),
                                                  ("hair/short/hair_parted.json", "dark_brown"),
                                                  ("torso/shirts/longsleeve/torso_clothes_longsleeve2_buttoned.json", "orange"),
                                                  ("legs/pants/legs_pants.json", "tan"), ("feet/shoes/feet_shoes_basic.json", "brown"),
                                                  ("headwear/coverings/bandana/hat_bandana.json", "red")]),
    ("St. Augustine Gym Leader", "female", "olive", [("head/heads/human/heads_human_female.json", "olive", "brown"),
                                                     ("hair/braids/hair_braid.json", "black"),
                                                     ("torso/shirts/longsleeve/torso_clothes_longsleeve2.json", "green"),
                                                     ("legs/pants/legs_pants.json", "purple"), ("feet/shoes/feet_shoes_basic.json", "black"),
                                                     ("headwear/accessories/glasses/facial_glasses.json", "brown")]),
    ("Tahoe Gym Leader", "male", "light", [("head/heads/human/heads_human_male.json", "light", "blue"), ("hair/short/hair_plain.json", "black"),
                                           ("torso/shirts/longsleeve/torso_clothes_longsleeve2_buttoned.json", "white"),
                                           ("legs/pants/legs_pants.json", "blue"), ("feet/shoes/feet_shoes_basic.json", "black")]),
    # Town staff share role cues: nurses wear the clinic's white buttoned shirt with pink below,
    # clerks a navy shop apron and guides a maroon cardigan.
    ("Nurse Coral", "female", "brown", [("head/heads/human/heads_human_female.json", "brown", "brown"),
                                        ("hair/afro/hair_dreadlocks_short.json", "black"),
                                        ("torso/shirts/longsleeve/torso_clothes_longsleeve2_buttoned.json", "white"),
                                        ("legs/skirts/legs_skirt_straight.json", "pink"), ("feet/shoes/feet_shoes_basic.json", "white")]),
    ("Clerk Marlin", "male", "black", [("head/heads/human/heads_human_male.json", "black", "brown"),
                                       ("hair/afro/hair_cornrows.json", "black"),
                                       ("torso/shirts/shortsleeve/torso_clothes_tshirt.json", "teal"),
                                       ("torso/aprons/torso_aprons_overalls.json", "navy"), ("legs/pants/legs_pants.json", "charcoal"),
                                       ("feet/shoes/feet_shoes_basic.json", "black")]),
    ("Skipper Wade", "male", "taupe", [("head/heads/human/heads_human_male.json", "taupe", "blue"), ("hair/bald/hair_buzzcut.json", "gray"),
                                       ("hair/beards/beards_beard.json", "gray"),
                                       ("torso/shirts/shortsleeve/torso_clothes_shortsleeve_cardigan.json", "maroon"),
                                       ("legs/shorts/legs_shorts.json", "navy"), ("feet/feet_sandals.json", "brown")]),
    ("Nurse Fern", "male", "olive", [("head/heads/human/heads_human_male.json", "olive", "green"),
                                     ("hair/short/hair_parted.json", "dark_brown"),
                                     ("torso/shirts/longsleeve/torso_clothes_longsleeve2_buttoned.json", "white"),
                                     ("legs/pants/legs_pants.json", "pink"), ("feet/shoes/feet_shoes_basic.json", "white")]),
    ("Clerk Basil", "male", "light", [("head/heads/human/heads_human_male.json", "light", "green"), ("hair/short/hair_mop.json", "ginger"),
                                      ("torso/shirts/longsleeve/torso_clothes_longsleeve2_buttoned.json", "forest"),
                                      ("torso/aprons/torso_aprons_overalls.json", "navy"), ("legs/pants/legs_pants.json", "tan"),
                                      ("feet/shoes/feet_shoes_basic.json", "black")]),
    ("Grower Ivy", "female", "olive", [("head/heads/human/heads_human_female.json", "olive", "green"),
                                       ("hair/pigtails/hair_pigtails.json", "chestnut"),
                                       ("torso/shirts/shortsleeve/torso_clothes_shortsleeve_cardigan.json", "maroon"),
                                       ("legs/pants/legs_pants.json", "forest"), ("feet/shoes/feet_shoes_basic.json", "brown"),
                                       ("headwear/coverings/bandana/hat_bandana.json", "yellow")]),
    ("Nurse Rosa", "female", "amber", [("head/heads/human/heads_human_female.json", "amber", "brown"),
                                       ("hair/braids/hair_braid.json", "black"),
                                       ("torso/shirts/longsleeve/torso_clothes_longsleeve2_buttoned.json", "white"),
                                       ("legs/skirts/legs_skirt_straight.json", "pink"), ("feet/shoes/feet_shoes_basic.json", "white")]),
    ("Clerk Tomas", "male", "amber", [("head/heads/human/heads_human_male.json", "amber", "brown"), ("hair/short/hair_swoop.json", "black"),
                                      ("hair/mustaches/beards_mustache.json", "black"),
                                      ("torso/shirts/shortsleeve/torso_clothes_shortsleeve_polo.json", "red"),
                                      ("torso/aprons/torso_aprons_overalls.json", "navy"), ("legs/pants/legs_pants.json", "brown"),
                                      ("feet/shoes/feet_shoes_basic.json", "black")]),
    ("Prospector Jay", "male", "bronze", [("head/heads/human/heads_human_male_elderly.json", "bronze", "gray"),
                                          ("hair/bald/hair_balding.json", "white"), ("hair/mustaches/beards_walrus.json", "white"),
                                          ("torso/shirts/shortsleeve/torso_clothes_shortsleeve_cardigan.json", "maroon"),
                                          ("legs/pants/legs_pants.json", "brown"), ("feet/shoes/feet_shoes_basic.json", "brown"),
                                          ("headwear/coverings/bandana/hat_bandana.json", "red")]),
    ("Nurse Pearl", "female", "light", [("head/heads/human/heads_human_female.json", "light", "blue"),
                                        ("hair/short/hair_pixie.json", "platinum"),
                                        ("torso/shirts/longsleeve/torso_clothes_longsleeve2_buttoned.json", "white"),
                                        ("legs/skirts/legs_skirt_straight.json", "pink"), ("feet/shoes/feet_shoes_basic.json", "white")]),
    ("Clerk Otto", "male", "light", [("head/heads/human/heads_human_male.json", "light", "blue"), ("hair/bald/hair_balding.json", "white"),
                                     ("torso/shirts/shortsleeve/torso_clothes_tshirt.json", "slate"),
                                     ("torso/aprons/torso_aprons_overalls.json", "navy"), ("legs/pants/legs_pants.json", "gray"),
                                     ("feet/shoes/feet_shoes_basic.json", "black"),
                                     ("headwear/accessories/glasses/facial_glasses.json", "brown")]),
    ("Painter Lark", "female", "light", [("head/heads/human/heads_human_female.json", "light", "blue"),
                                         ("hair/curly/hair_curly_long.json", "redhead"),
                                         ("torso/shirts/shortsleeve/torso_clothes_shortsleeve_cardigan.json", "maroon"),
                                         ("legs/skirts/legs_skirts_plain.json", "lavender"),
                                         ("feet/shoes/feet_shoes_basic.json", "black")]),
    ("Nurse Sage", "male", "taupe", [("head/heads/human/heads_human_male.json", "taupe", "brown"),
                                     ("hair/curly/hair_curly_short.json", "chestnut"), ("hair/beards/beards_trimmed.json", "chestnut"),
                                     ("torso/shirts/longsleeve/torso_clothes_longsleeve2_buttoned.json", "white"),
                                     ("legs/pants/legs_pants.json", "pink"), ("feet/shoes/feet_shoes_basic.json", "white")]),
    ("Clerk Reyes", "female", "olive", [("head/heads/human/heads_human_female.json", "olive", "brown"),
                                        ("hair/braids/hair_ponytail.json", "black"),
                                        ("torso/shirts/shortsleeve/torso_clothes_tshirt.json", "yellow"),
                                        ("torso/aprons/torso_aprons_overalls.json", "navy"), ("legs/pants/legs_pants.json", "charcoal"),
                                        ("feet/shoes/feet_shoes_basic.json", "black")]),
    ("Hiker Quinn", "male", "brown", [("head/heads/human/heads_human_male.json", "brown", "brown"),
                                      ("hair/afro/hair_flat_top_fade.json", "black"),
                                      ("torso/shirts/shortsleeve/torso_clothes_shortsleeve_cardigan.json", "maroon"),
                                      ("legs/shorts/legs_shorts.json", "tan"), ("feet/shoes/feet_shoes_basic.json", "brown"),
                                      ("headwear/coverings/bandana/hat_bandana.json", "orange")]),
    ("Nurse Marisol", "female", "bronze", [("head/heads/human/heads_human_female.json", "bronze", "brown"),
                                           ("hair/braids/hair_high_ponytail.json", "dark_brown"),
                                           ("torso/shirts/longsleeve/torso_clothes_longsleeve2_buttoned.json", "white"),
                                           ("legs/skirts/legs_skirt_straight.json", "pink"),
                                           ("feet/shoes/feet_shoes_basic.json", "white")]),
    ("Clerk Pedro", "male", "brown", [("head/heads/human/heads_human_male.json", "brown", "brown"),
                                      ("hair/bald/hair_high_and_tight.json", "black"), ("hair/beards/beards_5oclock_shadow.json", "black"),
                                      ("torso/shirts/shortsleeve/torso_clothes_shortsleeve_polo.json", "white"),
                                      ("torso/aprons/torso_aprons_overalls.json", "navy"), ("legs/pants/legs_pants.json", "navy"),
                                      ("feet/shoes/feet_shoes_basic.json", "black")]),
    ("Historian Hale", "female", "black", [("head/heads/human/heads_human_female.json", "black", "brown"),
                                           ("hair/braids/hair_topknot_short.json", "gray"),
                                           ("torso/shirts/shortsleeve/torso_clothes_shortsleeve_cardigan.json", "maroon"),
                                           ("legs/pants/legs_pants.json", "charcoal"), ("feet/shoes/feet_shoes_basic.json", "black"),
                                           ("headwear/accessories/glasses/facial_glasses.json", "brown")]),
    ("Nurse Linnea", "female", "light", [("head/heads/human/heads_human_female.json", "light", "green"),
                                         ("hair/long/hair_loose.json", "blonde"),
                                         ("torso/shirts/longsleeve/torso_clothes_longsleeve2_buttoned.json", "white"),
                                         ("legs/skirts/legs_skirt_straight.json", "pink"), ("feet/shoes/feet_shoes_basic.json", "white")]),
    ("Clerk Bjorn", "male", "light", [("head/heads/human/heads_human_male.json", "light", "blue"), ("hair/long/hair_long.json", "sandy"),
                                      ("hair/beards/beards_beard.json", "sandy"),
                                      ("torso/shirts/longsleeve/torso_clothes_longsleeve2_buttoned.json", "red"),
                                      ("torso/aprons/torso_aprons_overalls.json", "navy"), ("legs/pants/legs_pants.json", "charcoal"),
                                      ("feet/shoes/feet_shoes_basic.json", "black")]),
    ("Ranger Tess", "female", "amber", [("head/heads/human/heads_human_female.json", "amber", "green"),
                                        ("hair/long/hair_long_straight.json", "black"),
                                        ("torso/shirts/shortsleeve/torso_clothes_shortsleeve_cardigan.json", "maroon"),
                                        ("legs/pants/legs_pants.json", "forest"), ("feet/shoes/feet_shoes_basic.json", "brown")]),
    ("Beachcomber Wren", "female", "taupe", [("head/heads/human/heads_human_female.json", "taupe", "blue"),
                                             ("hair/long/hair_wavy.json", "sandy"),
                                             ("torso/shirts/shortsleeve/torso_clothes_shortsleeve_cardigan.json", "maroon"),
                                             ("legs/shorts/legs_shorts.json", "sky"), ("feet/shoes/feet_shoes_basic.json", "tan")]),
    # Townsfolk who add local colour (NPC role "local").
    ("Fisher Nell", "female", "bronze", [("head/heads/human/heads_human_female.json", "bronze", "brown"),
                                         ("hair/braids/hair_ponytail.json", "chestnut"),
                                         ("torso/shirts/longsleeve/torso_clothes_longsleeve2.json", "sky"),
                                         ("legs/pants/legs_pants.json", "navy"),
                                         ("feet/shoes/feet_shoes_basic.json", "brown"),
                                         ("headwear/coverings/bandana/hat_bandana.json", "blue")]),
    ("Gardener Pim", "male", "light", [("head/heads/human/heads_human_male_elderly.json", "light", "blue"),
                                       ("hair/bald/hair_balding.json", "white"),
                                       ("torso/shirts/longsleeve/torso_clothes_longsleeve2_buttoned.json", "green"),
                                       ("legs/pants/legs_pants.json", "tan"),
                                       ("feet/shoes/feet_shoes_basic.json", "brown"),
                                       ("hair/mustaches/beards_mustache.json", "white")]),
    ("Kai", "male", "amber", [("head/heads/human/heads_human_male.json", "amber", "brown"),
                              ("hair/short/hair_messy1.json", "black"),
                              ("torso/shirts/sleeveless/torso_clothes_sleeveless2_vneck.json", "orange"),
                              ("legs/shorts/legs_shorts.json", "teal"), ("feet/feet_sandals.json", "tan"),
                              ("headwear/accessories/glasses/facial_glasses_sunglasses.json", "sunglasses")]),
    ("Dockhand Rafe", "male", "black", [("head/heads/human/heads_human_male.json", "black", "brown"),
                                        ("hair/bald/hair_buzzcut.json", "black"),
                                        ("hair/beards/beards_trimmed.json", "black"),
                                        ("torso/shirts/sleeveless/torso_clothes_sleeveless_striped.json", "navy"),
                                        ("legs/pants/legs_pants.json", "slate"),
                                        ("feet/shoes/feet_shoes_basic.json", "black")]),
    ("Marisa", "female", "olive", [("head/heads/human/heads_human_female.json", "olive", "brown"),
                                   ("hair/long/hair_long_straight.json", "dark_brown"),
                                   ("torso/shirts/shortsleeve/torso_clothes_tshirt_scoop.json", "pink"),
                                   ("legs/shorts/legs_shorts.json", "white"),
                                   ("feet/shoes/feet_shoes_basic.json", "white")]),
    ("Old Rowan", "male", "taupe", [("head/heads/human/heads_human_male_elderly.json", "taupe", "brown"),
                                    ("hair/bald/hair_balding.json", "gray"), ("hair/beards/beards_beard.json", "gray"),
                                    ("torso/shirts/longsleeve/torso_clothes_longsleeve2_buttoned.json", "walnut"),
                                    ("legs/pants/legs_pants.json", "brown"),
                                    ("feet/shoes/feet_shoes_basic.json", "brown")]),
    ("Posy", "female", "light", [("head/heads/human/heads_human_female.json", "light", "green"),
                                 ("hair/pigtails/hair_pigtails.json", "strawberry"),
                                 ("torso/shirts/shortsleeve/torso_clothes_tshirt.json", "lavender"),
                                 ("legs/skirts/legs_skirts_plain.json", "green"),
                                 ("feet/shoes/feet_shoes_basic.json", "pink")]),
    ("Trader Lupe", "female", "amber", [("head/heads/human/heads_human_female.json", "amber", "brown"),
                                        ("hair/braids/hair_braid.json", "black"),
                                        ("torso/shirts/longsleeve/torso_clothes_longsleeve2.json", "orange"),
                                        ("legs/skirts/legs_skirts_plain.json", "maroon"),
                                        ("feet/shoes/feet_shoes_basic.json", "brown"),
                                        ("headwear/coverings/bandana/hat_bandana.json", "teal")]),
    ("Old Teo", "male", "bronze", [("head/heads/human/heads_human_male_elderly.json", "bronze", "brown"),
                                   ("hair/bald/hair_balding.json", "white"),
                                   ("hair/mustaches/beards_walrus.json", "white"),
                                   ("torso/shirts/shortsleeve/torso_clothes_shortsleeve_polo.json", "tan"),
                                   ("legs/pants/legs_pants.json", "charcoal"), ("feet/feet_sandals.json", "brown"),
                                   ("headwear/accessories/glasses/facial_glasses.json", "brown")]),
    ("Surfer Coby", "male", "bronze", [("head/heads/human/heads_human_male.json", "bronze", "brown"),
                                       ("hair/short/hair_messy1.json", "blonde"),
                                       ("torso/shirts/sleeveless/torso_clothes_sleeveless2_vneck.json", "sky"),
                                       ("legs/shorts/legs_shorts.json", "teal"),
                                       ("feet/feet_sandals.json", "tan")]),
    ("Barista Juno", "female", "light", [("head/heads/human/heads_human_female.json", "light", "green"),
                                         ("hair/bob/hair_bob.json", "red"),
                                         ("torso/shirts/shortsleeve/torso_clothes_tshirt.json", "maroon"),
                                         ("legs/pants/legs_pants.json", "charcoal"),
                                         ("feet/shoes/feet_shoes_basic.json", "black")]),
    ("Glider Pilot Nadia", "female", "olive", [("head/heads/human/heads_human_female.json", "olive", "brown"),
                                               ("hair/braids/hair_high_ponytail.json", "dark_brown"),
                                               ("torso/shirts/longsleeve/torso_clothes_longsleeve2.json", "orange"),
                                               ("legs/pants/legs_pants.json", "navy"),
                                               ("feet/shoes/feet_shoes_basic.json", "brown"),
                                               ("headwear/accessories/glasses/facial_glasses_sunglasses.json", "sunglasses")]),
    ("Old Fermin", "male", "taupe", [("head/heads/human/heads_human_male_elderly.json", "taupe", "brown"),
                                     ("hair/bald/hair_balding.json", "gray"),
                                     ("hair/beards/beards_beard.json", "gray"),
                                     ("torso/shirts/longsleeve/torso_clothes_longsleeve2_buttoned.json", "forest"),
                                     ("legs/pants/legs_pants.json", "brown"),
                                     ("feet/shoes/feet_shoes_basic.json", "brown"),
                                     ("headwear/accessories/glasses/facial_glasses.json", "brown")]),
    ("Lamplighter Inez", "female", "amber", [("head/heads/human/heads_human_female.json", "amber", "brown"),
                                             ("hair/braids/hair_braid.json", "black"),
                                             ("torso/shirts/longsleeve/torso_clothes_longsleeve2.json", "teal"),
                                             ("legs/skirts/legs_skirts_plain.json", "maroon"),
                                             ("feet/shoes/feet_shoes_basic.json", "black")]),
    ("Fisherman Abel", "male", "brown", [("head/heads/human/heads_human_male.json", "brown", "brown"),
                                         ("hair/bald/hair_buzzcut.json", "black"),
                                         ("hair/beards/beards_trimmed.json", "black"),
                                         ("torso/shirts/shortsleeve/torso_clothes_shortsleeve_polo.json", "white"),
                                         ("legs/pants/legs_pants.json", "slate"),
                                         ("feet/feet_sandals.json", "brown"),
                                         ("headwear/coverings/bandana/hat_bandana.json", "red")]),
    ("Skier Maren", "female", "light", [("head/heads/human/heads_human_female.json", "light", "blue"),
                                        ("hair/long/hair_loose.json", "blonde"),
                                        ("torso/shirts/longsleeve/torso_clothes_longsleeve2.json", "sky"),
                                        ("legs/pants/legs_pants.json", "purple"),
                                        ("feet/shoes/feet_shoes_basic.json", "white"),
                                        ("headwear/coverings/bandana/hat_bandana.json", "blue")]),
    ("Woodcutter Olaf", "male", "light", [("head/heads/human/heads_human_male.json", "light", "blue"),
                                          ("hair/short/hair_plain.json", "chestnut"),
                                          ("hair/beards/beards_beard.json", "sandy"),
                                          ("torso/shirts/longsleeve/torso_clothes_longsleeve2_buttoned.json", "red"),
                                          ("legs/pants/legs_pants.json", "blue"),
                                          ("feet/shoes/feet_shoes_basic.json", "brown")]),
]
MATERIAL_BASE = {"cloth": "white", "hair": "orange", "body": "light", "eye": "blue"}
# Allowed licenses, most permissive first; GPL-only layers are rejected.
PREFERENCE = ["CC0", "CC-BY 3.0+", "CC-BY 3.0", "CC-BY 4.0", "CC-BY", "OGA-BY 3.0+", "OGA-BY 3.0", "CC-BY-SA 3.0", "CC-BY-SA 4.0"]


def select_license(licenses):
    """Pick a layer's license. Art also offered under GPL uses its Creative Commons option."""
    allowed = PREFERENCE
    if any("GPL" in l for l in licenses) and any(l.startswith("CC") for l in licenses):
        allowed = [l for l in PREFERENCE if l.startswith("CC")]
    return next((l for l in allowed if l in licenses), None)


def git(src, *args):
    subprocess.run(["git", "-C", str(src), *args], check=True, stdout=subprocess.DEVNULL)


def main():
    src = Path(sys.argv[1]).resolve()
    tree = set(subprocess.run(["git", "-C", str(src), "ls-tree", "-r", "--name-only", "HEAD"],
                              check=True, capture_output=True, text=True).stdout.split())
    commit = subprocess.run(["git", "-C", str(src), "rev-parse", "HEAD"], check=True, capture_output=True, text=True).stdout.strip()
    git(src, "checkout", "HEAD", "--", "sheet_definitions", "palette_definitions")
    credits = {}

    def layers(defn, body, color, eyes=None):
        d = json.load(open(src / "sheet_definitions" / defn))
        for c in d.get("credits", []):
            credits[c["file"]] = c
        out = []
        for key in sorted(k for k in d if k.startswith("layer_")):
            base = d[key].get(body)
            if not base:
                raise SystemExit(f"{defn} has no {body} layer")
            rec = d.get("recolors")
            if rec:
                file = f"{base}walk.png"
                material = rec.get("material") or rec["color_1"]["material"]
                layer = {"file": file, "z": d[key]["zPos"], "material": material, "color": color}
                if eyes:
                    layer["eyes"] = eyes
            else:
                file = f"{base}walk/{color}.png"
                layer = {"file": file, "z": d[key]["zPos"]}
            if "spritesheets/" + file not in tree:
                raise SystemExit(f"missing {file} for {defn}")
            # The idle sheet's second frame is the character's breath; a few layers have none.
            idle = file.replace("/walk.png", "/idle.png").replace("/walk/", "/idle/")
            if "spritesheets/" + idle in tree:
                layer["idle"] = idle
            out.append(layer)
        return out

    chars, used = [], {}
    for name, body, skin, parts in CHARACTERS:
        ls = layers(SKIN, body, skin)
        for part in parts:
            ls += layers(part[0], body, part[1], part[2] if len(part) > 2 else None)
        ls.sort(key=lambda l: l["z"])
        chars.append({"name": name, "layers": ls})
        for l in ls:
            used[l["file"]] = None
            if "idle" in l:
                used[l["idle"]] = None
    files = ["spritesheets/" + f for f in used]
    git(src, "checkout", "HEAD", "--", *files)
    if OUT.exists():
        shutil.rmtree(OUT)
    rows = []
    for f in used:
        dst = OUT / "spritesheets" / f
        dst.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy(src / "spritesheets" / f, dst)
        # Credits apply to the longest matching file or directory in the sheet definitions.
        key = max((k for k in credits if f == k or f.startswith(k.rstrip("/") + "/")), key=len, default=None)
        if key is None:
            raise SystemExit(f"no credits for {f}")
        row = credits[key]
        licenses = row["licenses"]
        chosen = select_license(licenses)
        if chosen is None:
            raise SystemExit(f"{f} has no acceptable license: {licenses}")
        rows.append({"file": f, "authors": row["authors"], "licenses": licenses, "selected": chosen,
                     "notes": row.get("notes", ""), "urls": row["urls"]})
    for material in MATERIAL_BASE:
        p = src / "palette_definitions" / material / f"{material}_ulpc.json"
        (OUT / "palette_definitions" / material).mkdir(parents=True, exist_ok=True)
        shutil.copy(p, OUT / "palette_definitions" / material / p.name)
    json.dump({"commit": commit, "source": "https://github.com/LiberatedPixelCup/Universal-LPC-Spritesheet-Character-Generator",
               "layers": rows}, open(OUT / "credits.json", "w"), indent=1)
    json.dump({"commit": commit, "materials": MATERIAL_BASE, "characters": chars},
              open(ROOT / "art" / "characters.json", "w"), indent=1)
    print(f"{len(chars)} characters, {len(used)} layer sheets from {commit}")


if __name__ == "__main__":
    main()
