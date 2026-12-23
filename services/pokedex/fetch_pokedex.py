#!/usr/bin/env python3
"""Rebuild pokedex.json from PokeAPI with the Python standard library.

The Go binary embeds pokedex.json. Review the diff before committing it.
Try a smaller fetch with --limit 5 --out /tmp/pokedex-sample.json.
"""

import argparse
import json
import re
import sys
import time
import urllib.error
import urllib.request
from pathlib import Path

API = "https://pokeapi.co/api/v2"
OUT = Path(__file__).with_name("pokedex.json")

DEX_SIZE = 100

MOVES_PER_POKEMON = 6

# Prefer newer English descriptions for their sentence case.
VERSION_PREFERENCE = [
    "scarlet", "violet", "legends-arceus", "brilliant-diamond",
    "shining-pearl", "sword", "shield", "lets-go-pikachu",
    "lets-go-eevee", "ultra-sun", "ultra-moon", "sun", "moon",
    "omega-ruby", "alpha-sapphire", "x", "y", "black-2", "white-2",
    "black", "white", "heartgold", "soulsilver", "platinum", "diamond",
    "pearl", "firered", "leafgreen", "emerald", "ruby", "sapphire",
    "crystal", "gold", "silver", "yellow", "blue", "red",
]


# PokeAPI returned 403 for urllib's default User-Agent.
USER_AGENT = "pokedex-fetch/1.0 (github.com/ChristopherScot/pokemon)"


def get(url: str, attempts: int = 4) -> dict:
    req = urllib.request.Request(url, headers={"User-Agent": USER_AGENT})
    for attempt in range(attempts):
        try:
            with urllib.request.urlopen(req, timeout=30) as resp:
                return json.load(resp)
        except (urllib.error.URLError, TimeoutError, json.JSONDecodeError) as err:
            if attempt == attempts - 1:
                raise SystemExit(f"giving up on {url}: {err}")
            wait = 2 ** attempt
            print(f"  retrying {url} in {wait}s ({err})", file=sys.stderr)
            time.sleep(wait)
    raise AssertionError("unreachable")


def clean(text: str) -> str:
    return re.sub(r"\s+", " ", text.replace("\x0c", " ")).strip()


def english(entries: list) -> list:
    return [e for e in entries if e["language"]["name"] == "en"]


def pick_flavor(entries: list) -> str:
    by_version = {}
    for e in english(entries):
        by_version.setdefault(e["version"]["name"], e["flavor_text"])
    for version in VERSION_PREFERENCE:
        if version in by_version:
            return clean(by_version[version])
    return clean(next(iter(by_version.values()))) if by_version else ""


def move_flavor(entries: list) -> str:
    """Use the last English entry. Moves use groups of game versions."""
    en = english(entries)
    return clean(en[-1]["flavor_text"]) if en else ""


def fetch_move(name: str) -> dict:
    m = get(f"{API}/move/{name}")
    effects = english(m["effect_entries"])
    return {
        "name": name,
        "type": m["type"]["name"],
        "power": m["power"] or 0,
        "description": move_flavor(m["flavor_text_entries"]),
        # Keep PokeAPI's $effect_chance placeholders in the short effect.
        "effect": clean(effects[0]["short_effect"]) if effects else "",
        # A null accuracy bypasses the accuracy check. A value of 100 still
        # uses it.
        "accuracy": m["accuracy"],
        "pp": m["pp"],
        "damageClass": m["damage_class"]["name"],
    }


def fetch_pokemon(dex_id: int, move_cache: dict) -> dict:
    p = get(f"{API}/pokemon/{dex_id}")
    s = get(f"{API}/pokemon-species/{dex_id}")

    stats = {st["stat"]["name"]: st["base_stat"] for st in p["stats"]}
    genera = [g["genus"] for g in s["genera"] if g["language"]["name"] == "en"]

    # Keep PokeAPI order. Sorting changes which six moves a Pokémon brings to
    # battle. Some have fewer, including Weedle with four.
    moves = []
    for entry in p["moves"][:MOVES_PER_POKEMON]:
        name = entry["move"]["name"]
        if name not in move_cache:
            move_cache[name] = fetch_move(name)
        moves.append(name)

    learnable = []
    for entry in p["moves"]:
        name = entry["move"]["name"]
        if name not in move_cache:
            move_cache[name] = fetch_move(name)
        learnable.append(name)

    return {
        "id": p["id"],
        "name": p["name"],
        "types": [t["type"]["name"] for t in p["types"]],
        "height": p["height"],
        "weight": p["weight"],
        "description": pick_flavor(s["flavor_text_entries"]),
        "genus": genera[0] if genera else "",
        "habitat": (s.get("habitat") or {}).get("name", ""),
        "baseHp": stats["hp"],
        "baseAttack": stats["attack"],
        "baseDefense": stats["defense"],
        "baseSpecialAttack": stats["special-attack"],
        "baseSpecialDefense": stats["special-defense"],
        "baseSpeed": stats["speed"],
        "sprite": p["sprites"]["front_default"],
        "artwork": (p["sprites"].get("other", {})
                    .get("official-artwork", {})
                    .get("front_default") or ""),
        "evolvesFrom": (s.get("evolves_from_species") or {}).get("name", ""),
        "legendary": s["is_legendary"] or s["is_mythical"],
        "moves": moves,
        "learnableMoves": learnable,
    }


def main() -> None:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--limit", type=int, default=DEX_SIZE,
                    help=f"how many Pokemon to fetch (default {DEX_SIZE})")
    ap.add_argument("--out", type=Path, default=OUT)
    args = ap.parse_args()

    move_cache: dict = {}
    dex = []
    for dex_id in range(1, args.limit + 1):
        entry = fetch_pokemon(dex_id, move_cache)
        dex.append(entry)
        print(f"{dex_id:3d}/{args.limit} {entry['name']}", file=sys.stderr)

    doc = {
        "pokemon": dex,
        "moves": [move_cache[k] for k in sorted(move_cache)],
    }
    args.out.write_text(json.dumps(doc, indent=2, ensure_ascii=False) + "\n")
    print(f"\nwrote {args.out} - {len(dex)} Pokemon, "
          f"{len(move_cache)} moves in the catalogue", file=sys.stderr)


if __name__ == "__main__":
    main()
