-- Every lobby read runs SweepTrainers. Index last_seen so Postgres
-- can find idle trainers without scanning the table. With 200,000
-- trainers and none due for deletion, the sweep took 22 ms with the
-- index, down from 66 ms with a sequential scan.
CREATE INDEX IF NOT EXISTS trainers_last_seen_idx ON trainers (last_seen);
