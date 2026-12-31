-- 0096_account_close.sql: deleting your own account (Settings › Account).
-- A team whose only member deletes their account goes with them. Its rows here are removed at once;
-- what lives outside this database (events, recordings, source maps) is removed by the purge below,
-- once at once and again a day later, for anything that arrived in between.
CREATE TABLE purge_queue (
  project_id      INTEGER PRIMARY KEY,  -- no foreign key: the project row is already gone
  organisation_id INTEGER NOT NULL,
  queued_at       TEXT NOT NULL,
  next_at         TEXT NOT NULL,
  passes          INTEGER NOT NULL DEFAULT 0,
  done_at         TEXT,
  error           TEXT
);
CREATE INDEX purge_queue_due ON purge_queue (next_at) WHERE done_at IS NULL;
