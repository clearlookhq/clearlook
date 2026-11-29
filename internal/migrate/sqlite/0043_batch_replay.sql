-- 0043_batch_replay.sql: `platform ingest replay` (PRD 6.3.5, AR-07) marks batches to run through
-- ingestion again: 1 = asked for, 2 = queued. The worker checks every id against the event store,
-- so a replay restores what is missing and never stores an event twice.
ALTER TABLE batch_log_index ADD COLUMN replay INTEGER NOT NULL DEFAULT 0;
CREATE INDEX batch_log_replay ON batch_log_index (replay) WHERE replay > 0;
