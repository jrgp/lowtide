"""Shared character recipes for rendering and attribution."""

import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


def recipes():
    data = json.loads((ROOT / "art/characters.json").read_text())
    catalog = json.loads((ROOT / "internal/game/appearances.json").read_text())
    characters = data["characters"]
    for i, character in enumerate(characters):
        character["sheet"] = f"person-{i}.png"
    for look in catalog:
        if "sheet" in look:
            continue
        layers = [layer.copy() for layer in characters[look["base"]]["layers"]]
        cloth = iter(look["cloth"])
        for layer in layers:
            match layer.get("material"):
                case "cloth":
                    layer["color"] = next(cloth)
                case "body":
                    layer["color"] = look["skin"]
                case "hair":
                    layer["color"] = look["hair"]
        if next(cloth, None) is not None:
            raise ValueError(f"{look['name']}: too many cloth colors")
        characters.append({"sheet": f"look-{look['id']}.png", "name": look["name"], "layers": layers})
    return data
