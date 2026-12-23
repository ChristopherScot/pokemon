-- The lobby reads waiting battles in descending creation order.
-- With 4,000 waiting out of 200,000 battles, the old index covered
-- the whole table and took several MB. A bitmap heap scan followed
-- by a sort took 17 ms in total. The 104 kB partial index
-- returns rows in order. With LIMIT 100 the query took 0.1 ms.
--
-- The runner wraps each migration in a transaction. Using CREATE INDEX
-- CONCURRENTLY would require running this statement outside it.
CREATE INDEX IF NOT EXISTS battles_waiting_partial_idx
    ON battles (created_at DESC)
    WHERE status = 'waiting';

DROP INDEX IF EXISTS battles_waiting_idx;
