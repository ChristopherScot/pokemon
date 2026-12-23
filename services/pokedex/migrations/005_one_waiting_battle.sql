-- A trainer can have one open invitation. In a production test, eight
-- of twelve concurrent requests with the same token passed the old
-- count-then-insert check and created battles.
--
-- Postgres needs the opener's token on the battles row to enforce
-- uniqueness across invitations. Copy it from side 0 while waiting.
-- A join clears the token, freeing the trainer to open another battle.
-- A new trainer who reclaims the name gets a different token.
ALTER TABLE battles ADD COLUMN IF NOT EXISTS waiting_for_token text;

-- Backfill the oldest waiting battle for each opener. The unique
-- index would reject a second row with the same token.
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
