-- 0047_copy_erasures.sql: deletions that must reach the teams' own copies (PRD 39, erasure). Each copy
-- file that holds matching rows is rewritten without them; days already rolled up are rolled again.
CREATE TABLE copy_erasures (
  id           INTEGER PRIMARY KEY,
  project_id   INTEGER NOT NULL,
  what         TEXT NOT NULL,      -- said on screen: "A person's data", "Events: …"
  cond         TEXT NOT NULL,      -- over the copy's columns, values written in
  kinds        TEXT NOT NULL,      -- events,error_events
  status       TEXT NOT NULL DEFAULT 'pending', -- pending | done | failed
  files_total  INTEGER NOT NULL DEFAULT 0,
  files_done   INTEGER NOT NULL DEFAULT 0,
  rows_removed INTEGER NOT NULL DEFAULT 0,
  error        TEXT,
  next_try_at  TEXT NOT NULL DEFAULT '',
  created_at   TEXT NOT NULL,
  finished_at  TEXT
);
CREATE TABLE copy_erasure_files (
  erasure_id     INTEGER NOT NULL REFERENCES copy_erasures(id) ON DELETE CASCADE,
  destination_id INTEGER NOT NULL,
  key            TEXT NOT NULL,
  removed        INTEGER NOT NULL,
  PRIMARY KEY (erasure_id, destination_id, key)
);
CREATE TABLE copy_erasure_hours (
  erasure_id INTEGER NOT NULL REFERENCES copy_erasures(id) ON DELETE CASCADE,
  hour       TEXT NOT NULL,
  PRIMARY KEY (erasure_id, hour)
);
