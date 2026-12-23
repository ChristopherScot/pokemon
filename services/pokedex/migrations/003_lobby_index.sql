-- With 4,000 invitations among 200,000 battles, the bitmap heap scan and sort
-- took 17 ms. The 104 kB partial index returned the newest 100 in order in
-- 0.1 ms.
--
-- The migration runs in a transaction, which rules out CREATE INDEX
-- CONCURRENTLY.
CREATE INDEX IF NOT EXISTS battles_waiting_partial_idx
    ON battles (created_at DESC)
    WHERE status = 'waiting';

DROP INDEX IF EXISTS battles_waiting_idx;
