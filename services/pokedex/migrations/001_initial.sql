-- Keep table names unqualified. Each test run sets search_path to its
-- own schema. A name like public.battles bypasses that protection.
--
-- The service loads the catalogue at startup and shares battle state
-- through Postgres. migrate.go applies each file in a transaction and
-- serializes concurrent startups with an advisory lock.

CREATE TABLE IF NOT EXISTS schema_migrations (
    version    INTEGER PRIMARY KEY,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Reference data

CREATE TABLE IF NOT EXISTS pokemon (
    id                   INTEGER PRIMARY KEY,
    name                 TEXT NOT NULL UNIQUE,
    description          TEXT NOT NULL DEFAULT '',
    genus                TEXT NOT NULL DEFAULT '',
    habitat              TEXT NOT NULL DEFAULT '',
    -- Each Pokemon has one or two types. The API filters them in memory.
    types                TEXT[] NOT NULL,
    height               INTEGER NOT NULL,
    weight               INTEGER NOT NULL,
    sprite               TEXT NOT NULL,
    artwork              TEXT NOT NULL DEFAULT '',
    evolves_from         TEXT NOT NULL DEFAULT '',
    legendary            BOOLEAN NOT NULL DEFAULT false,
    -- Reject missing base stats during seeding. The damage formula
    -- divides by the defender's defense.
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

-- A move can appear in both the battle and learnable sets. The kind
-- distinguishes the two rows. Keep PokeAPI's order in slot because
-- the first six moves, or fewer if necessary, form the battle set.
CREATE TABLE IF NOT EXISTS pokemon_moves (
    pokemon_id INTEGER NOT NULL REFERENCES pokemon(id) ON DELETE CASCADE,
    move_name  TEXT NOT NULL REFERENCES moves(name) ON DELETE CASCADE,
    kind       TEXT NOT NULL CHECK (kind IN ('battle', 'learnable')),
    slot       INTEGER NOT NULL,
    PRIMARY KEY (pokemon_id, move_name, kind)
);

CREATE INDEX IF NOT EXISTS pokemon_moves_lookup_idx
    ON pokemon_moves (pokemon_id, kind, slot);

-- Game state

-- Authenticated requests identify a trainer by token. The name index
-- below resolves competing registrations across replicas.
CREATE TABLE IF NOT EXISTS trainers (
    token      TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- "Ash" and "ash" claim the same name.
CREATE UNIQUE INDEX IF NOT EXISTS trainers_name_key ON trainers (lower(name));

-- Read and write the teams and event log together as JSONB. Keep
-- status and timestamps in columns for the lobby and expiry queries.
-- Clients poll the version. SERIALIZABLE transactions detect concurrent
-- writes to the battle row.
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

-- The lobby orders invitations by creation time. The sweep uses
-- touched_at to find idle battles.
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
