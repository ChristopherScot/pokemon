-- Concurrent registrations compete on lower(name). The store maps a
-- duplicate key to errNameTaken.

-- name: RegisterTrainer :one
INSERT INTO trainers (token, name) VALUES ($1, $2)
RETURNING token, name, created_at, last_seen;

-- name: TrainerByToken :one
SELECT token, name, created_at, last_seen FROM trainers WHERE token = $1;

-- name: TouchTrainer :exec
UPDATE trainers SET last_seen = now() WHERE token = $1;

-- name: SweepTrainers :exec
-- Deleting a trainer cascades to battle_sides, even for a pending invitation.
-- Sweep battles first and keep trainers with any remaining side. NOT EXISTS
-- lets Postgres check the index per candidate.
DELETE FROM trainers t
WHERE t.last_seen < $1
  AND NOT EXISTS (SELECT 1 FROM battle_sides s WHERE s.trainer_token = t.token);

-- name: CreateBattle :exec
-- Two requests can pass the count check together. The unique index rejects
-- the second insert with 23505, which the API maps to 409.
INSERT INTO battles (
    id, status, version, turn, turn_number, winner, state, waiting_for_token
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: GetBattle :one
SELECT id, status, version, turn, turn_number, winner,
       created_at, touched_at, state
FROM battles WHERE id = $1;

-- name: GetBattleForUpdate :one
-- Run this read and UpdateBattle in one SERIALIZABLE transaction.
-- If another writer changes the same row, retry the transaction on
-- SQLSTATE 40001. This SELECT takes no explicit row lock.
SELECT id, status, version, turn, turn_number, winner,
       created_at, touched_at, state
FROM battles WHERE id = $1;

-- name: UpdateBattle :exec
UPDATE battles SET
    status = $2,
    version = version + 1,
    turn = $3,
    turn_number = $4,
    winner = $5,
    state = $6,
    touched_at = now(),
    -- A join frees the opener to post another invitation.
    waiting_for_token = CASE WHEN $2 = 'waiting' THEN waiting_for_token ELSE NULL END
WHERE id = $1;

-- name: ListWaitingBattles :many
-- Bound JSONB decoding and let Postgres stop after 100 index entries. See
-- migration 003.
SELECT id, status, version, turn, turn_number, winner,
       created_at, touched_at, state
FROM battles
WHERE status = 'waiting'
ORDER BY created_at DESC
LIMIT 100;

-- name: SweepBattles :exec
-- Each lobby read or battle creation sweeps one batch. Lobby polling leaves
-- touched_at unchanged until a join.
--
-- Each deletion fires a cascade trigger. With 193,000 expired battles, one
-- batch of 1,000 took 37 ms. Deleting the backlog at once took 992 ms. With
-- no expired rows, the batch took 3.1 ms versus 5.8 ms without a limit.
DELETE FROM battles WHERE id IN (
    SELECT b.id FROM battles b
    WHERE (b.status <> 'waiting' AND b.touched_at < @active_before)
       OR (b.status =  'waiting' AND b.touched_at < @waiting_before)
    ORDER BY b.touched_at
    LIMIT @batch_size
);

-- name: AddBattleSide :exec
INSERT INTO battle_sides (battle_id, idx, trainer_token)
VALUES ($1, $2, $3)
ON CONFLICT (battle_id, idx) DO UPDATE SET
    trainer_token = EXCLUDED.trainer_token;

-- name: BattleSidesFor :many
SELECT battle_id, idx, trainer_token
FROM battle_sides WHERE battle_id = $1 ORDER BY idx;

-- name: ActiveBattleForTrainer :one
-- ActiveBattleForTrainer returns the most recently updated waiting or active battle.
SELECT b.id, b.status, b.version, b.turn, b.turn_number, b.winner,
       b.created_at, b.touched_at, b.state
FROM battles b
JOIN battle_sides s ON s.battle_id = b.id
WHERE s.trainer_token = $1 AND b.status <> 'finished'
ORDER BY b.touched_at DESC
LIMIT 1;

-- name: DeleteBattleSidesFrom :exec
DELETE FROM battle_sides WHERE battle_id = $1 AND idx >= $2;
-- name: CountOpenBattlesFor :one
-- Side 0 opens the invitation.
SELECT count(*) FROM battles b
JOIN battle_sides s ON s.battle_id = b.id AND s.idx = 0
WHERE b.status = 'waiting' AND s.trainer_token = $1;
