-- These queries coordinate trainer registrations and battle updates across
-- replicas. The database enforces uniqueness and detects conflicting turns.

-- name: RegisterTrainer :one
-- The unique index on lower(name) resolves concurrent claims. The store
-- maps a duplicate key to errNameTaken.
INSERT INTO trainers (token, name) VALUES ($1, $2)
RETURNING token, name, created_at, last_seen;

-- name: TrainerByToken :one
SELECT token, name, created_at, last_seen FROM trainers WHERE token = $1;

-- name: TouchTrainer :exec
-- Update last_seen after lookup. If this write fails, the lookup still stands.
UPDATE trainers SET last_seen = now() WHERE token = $1;

-- name: SweepTrainers :exec
-- Release idle trainers' names after the lobby sweeps expired battles.
-- Keep trainers who still have a battle_sides row. Deleting a trainer
-- would cascade to that row, even for a player waiting in the lobby.
--
-- trainer_token is non-null, so NOT IN would select the same rows.
-- NOT EXISTS lets Postgres check the index for each candidate without
-- building the full set of tokens. With 200,000 trainers and none due
-- for deletion, the sweep took 22 ms, down from 66 ms.
DELETE FROM trainers t
WHERE t.last_seen < $1
  AND NOT EXISTS (SELECT 1 FROM battle_sides s WHERE s.trainer_token = t.token);

-- name: CreateBattle :exec
-- Two requests can pass the open-battle count check at once. The unique
-- index on waiting_for_token rejects the second insert with SQLSTATE
-- 23505, which the handler reports as 409.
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
-- Increment the version with each write so polling clients can detect a change.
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
-- Return the newest 100 invitations. Go decodes a JSONB document for
-- each row. The limit also lets Postgres stop early in the partial
-- index from migration 003. On 200,000 battles, the query took 0.1 ms
-- with the index and limit, down from 17 ms with a sort.
SELECT id, status, version, turn, turn_number, winner,
       created_at, touched_at, state
FROM battles
WHERE status = 'waiting'
ORDER BY created_at DESC
LIMIT 100;

-- name: SweepBattles :exec
-- Battle creation and lobby reads each run one batch, oldest first.
-- ON DELETE CASCADE removes the corresponding battle_sides rows.
-- Polling leaves touched_at unchanged. Waiting battles need a longer
-- grace period because the first update happens when an opponent joins.
--
-- A large backlog can force a sequential scan and a foreign key trigger
-- per deletion. With 193,000 expired battles, deleting all of them took
-- 992 ms and 193,000 trigger calls. One batch of 1,000 took 37 ms and
-- 1,000 calls. With no rows to delete, the unbounded query took 5.8 ms
-- and the batched query took 3.1 ms.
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
-- Find the most recently touched unfinished battle for a trainer.
-- The token index on battle_sides avoids scanning JSONB documents.
SELECT b.id, b.status, b.version, b.turn, b.turn_number, b.winner,
       b.created_at, b.touched_at, b.state
FROM battles b
JOIN battle_sides s ON s.battle_id = b.id
WHERE s.trainer_token = $1 AND b.status <> 'finished'
ORDER BY b.touched_at DESC
LIMIT 1;

-- name: DeleteBattleSidesFrom :exec
-- Remove any side rows beyond the end of the saved list.
DELETE FROM battle_sides WHERE battle_id = $1 AND idx >= $2;
-- name: CountOpenBattlesFor :one
-- Count the trainer's invitations before creating another. Side 0 is
-- the opener. Once side 1 joins, the battle leaves the lobby.
SELECT count(*) FROM battles b
JOIN battle_sides s ON s.battle_id = b.id AND s.idx = 0
WHERE b.status = 'waiting' AND s.trainer_token = $1;
