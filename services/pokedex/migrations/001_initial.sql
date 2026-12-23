-- Keep table names unqualified. Each test run sets search_path to its
-- own schema. A name like public.battles bypasses that protection.

CREATE TABLE IF NOT EXISTS schema_migrations (
    version    INTEGER PRIMARY KEY,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS pokemon (
    id                   INTEGER PRIMARY KEY,
    name                 TEXT NOT NULL UNIQUE,
    description          TEXT NOT NULL DEFAULT '',
    genus                TEXT NOT NULL DEFAULT '',
    habitat              TEXT NOT NULL DEFAULT '',
    types                TEXT[] NOT NULL,
    height               INTEGER NOT NULL,
    weight               INTEGER NOT NULL,
    sprite               TEXT NOT NULL,
    artwork              TEXT NOT NULL DEFAULT '',
    evolves_from         TEXT NOT NULL DEFAULT '',
    legendary            BOOLEAN NOT NULL DEFAULT false,
    -- The damage calculation divides by the defender's defense.
    base_hp              INTEGER NOT NULL CHECK (base_hp > 0),
    base_attack          INTEGER NOT NULL CHECK (base_attack > 0),
    base_defense         INTEGER NOT NULL CHECK (base_defense > 0),
    base_special_attack  INTEGER NOT NULL CHECK (base_special_attack > 0),
    base_special_defense INTEGER NOT NULL CHECK (base_special_defense > 0),
    base_speed           INTEGER NOT NULL CHECK (base_speed > 0)
);

CREATE INDEX IF NOT EXISTS pokemon_types_idx ON pokemon USING GIN (types);

CREATE TABLE IF NOT EXISTS moves (
    name         TEXT PRIMARY KEY,
    type         TEXT NOT NULL,
    power        INTEGER NOT NULL DEFAULT 0,
    description  TEXT NOT NULL DEFAULT '',
    effect       TEXT NOT NULL DEFAULT '',
    -- PokeAPI uses NULL for a move that skips the accuracy check.
    accuracy     INTEGER,
    pp           INTEGER NOT NULL DEFAULT 0,
    damage_class TEXT NOT NULL DEFAULT 'status'
);

-- A move can belong to both sets. Preserve PokeAPI order in slot so the first
-- six moves form the battle set.
CREATE TABLE IF NOT EXISTS pokemon_moves (
    pokemon_id INTEGER NOT NULL REFERENCES pokemon(id) ON DELETE CASCADE,
    move_name  TEXT NOT NULL REFERENCES moves(name) ON DELETE CASCADE,
    kind       TEXT NOT NULL CHECK (kind IN ('battle', 'learnable')),
    slot       INTEGER NOT NULL,
    PRIMARY KEY (pokemon_id, move_name, kind)
);

CREATE INDEX IF NOT EXISTS pokemon_moves_lookup_idx
    ON pokemon_moves (pokemon_id, kind, slot);

CREATE TABLE IF NOT EXISTS trainers (
    token      TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS trainers_name_key ON trainers (lower(name));

-- Keep status and timestamps outside JSONB so the lobby and expiry queries
-- can use indexes.
CREATE TABLE IF NOT EXISTS battles (
    id          TEXT PRIMARY KEY,
    status      TEXT NOT NULL,
    version     INTEGER NOT NULL DEFAULT 0,
    turn        INTEGER NOT NULL DEFAULT 0,
    turn_number INTEGER NOT NULL DEFAULT 0,
    winner      TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    touched_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    state       JSONB NOT NULL
);

CREATE INDEX IF NOT EXISTS battles_waiting_idx
    ON battles (status, created_at DESC);
CREATE INDEX IF NOT EXISTS battles_touched_idx ON battles (touched_at);

-- Index trainer membership separately so a token lookup can find
-- battles without scanning their JSONB state.
CREATE TABLE IF NOT EXISTS battle_sides (
    battle_id     TEXT NOT NULL REFERENCES battles(id) ON DELETE CASCADE,
    idx           INTEGER NOT NULL,
    trainer_token TEXT NOT NULL REFERENCES trainers(token) ON DELETE CASCADE,
    PRIMARY KEY (battle_id, idx)
);

CREATE INDEX IF NOT EXISTS battle_sides_trainer_idx
    ON battle_sides (trainer_token);
