-- Eight of twelve concurrent requests with one token created invitations in a
-- production test. A unique index on the opener's token closes the race.
-- Joining clears the token, and a trainer who reclaims a name gets a new
-- token.
ALTER TABLE battles ADD COLUMN IF NOT EXISTS waiting_for_token text;

-- Backfill only the oldest invitation per opener to avoid duplicate keys.
UPDATE battles b
SET waiting_for_token = s.trainer_token
FROM battle_sides s
WHERE s.battle_id = b.id
  AND s.idx = 0
  AND b.status = 'waiting'
  AND b.waiting_for_token IS NULL
  AND b.id = (
      SELECT b2.id FROM battles b2
      JOIN battle_sides s2 ON s2.battle_id = b2.id AND s2.idx = 0
      WHERE s2.trainer_token = s.trainer_token AND b2.status = 'waiting'
      ORDER BY b2.created_at
      LIMIT 1
  );

-- Leave duplicate invitations in place with NULL tokens. The index skips
-- them, but CountOpenBattlesFor still counts them until someone joins
-- or the sweep deletes them.
CREATE UNIQUE INDEX IF NOT EXISTS battles_one_waiting_per_trainer
    ON battles (waiting_for_token)
    WHERE waiting_for_token IS NOT NULL;
