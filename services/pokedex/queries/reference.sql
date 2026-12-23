-- The API caches the catalogue at startup. Restart it after reseeding.

-- name: ListPokemon :many
SELECT * FROM pokemon ORDER BY id;

-- name: ListMoves :many
SELECT * FROM moves ORDER BY name;

-- name: ListPokemonMoves :many
-- The Go loader relies on PokeAPI slot order within each move set.
SELECT pokemon_id, move_name, kind, slot
FROM pokemon_moves
ORDER BY pokemon_id, kind, slot;

-- name: CountPokemon :one
SELECT count(*) FROM pokemon;

-- Reseeding updates existing entries without deleting trainers or battles.

-- name: UpsertPokemon :exec
INSERT INTO pokemon (
    id, name, description, genus, habitat, types, height, weight,
    sprite, artwork, evolves_from, legendary,
    base_hp, base_attack, base_defense,
    base_special_attack, base_special_defense, base_speed
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12,
    $13, $14, $15, $16, $17, $18
)
ON CONFLICT (id) DO UPDATE SET
    name = EXCLUDED.name,
    description = EXCLUDED.description,
    genus = EXCLUDED.genus,
    habitat = EXCLUDED.habitat,
    types = EXCLUDED.types,
    height = EXCLUDED.height,
    weight = EXCLUDED.weight,
    sprite = EXCLUDED.sprite,
    artwork = EXCLUDED.artwork,
    evolves_from = EXCLUDED.evolves_from,
    legendary = EXCLUDED.legendary,
    base_hp = EXCLUDED.base_hp,
    base_attack = EXCLUDED.base_attack,
    base_defense = EXCLUDED.base_defense,
    base_special_attack = EXCLUDED.base_special_attack,
    base_special_defense = EXCLUDED.base_special_defense,
    base_speed = EXCLUDED.base_speed;

-- name: UpsertMove :exec
INSERT INTO moves (
    name, type, power, description, effect, accuracy, pp, damage_class
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (name) DO UPDATE SET
    type = EXCLUDED.type,
    power = EXCLUDED.power,
    description = EXCLUDED.description,
    effect = EXCLUDED.effect,
    accuracy = EXCLUDED.accuracy,
    pp = EXCLUDED.pp,
    damage_class = EXCLUDED.damage_class;

-- name: UpsertPokemonMoves :exec
INSERT INTO pokemon_moves (pokemon_id, move_name, kind, slot)
SELECT
    unnest(@pokemon_ids::int[]),
    unnest(@move_names::text[]),
    unnest(@kinds::text[]),
    unnest(@slots::int[])
ON CONFLICT (pokemon_id, move_name, kind) DO UPDATE SET
    slot = EXCLUDED.slot;

-- name: DeletePokemonMovesFor :exec
-- Clear this Pokemon's links before seeding so removed moves disappear.
DELETE FROM pokemon_moves WHERE pokemon_id = $1;
