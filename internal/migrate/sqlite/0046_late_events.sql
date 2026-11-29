-- 0046_late_events.sql: late events re-roll their day (checked_at is how far received events were
-- looked at); events more than 7 days late are dropped and counted here (PRD 43.7)
ALTER TABLE rollup_state ADD COLUMN checked_at TEXT NOT NULL DEFAULT '';
CREATE TABLE data_quality (
  project_id INTEGER NOT NULL,
  day        TEXT NOT NULL,
  kind       TEXT NOT NULL, -- too_late
  n          INTEGER NOT NULL,
  PRIMARY KEY (project_id, day, kind)
);
