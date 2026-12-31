-- 0100_diagnosis_prove.sql: Diagnosis phase 3: is it you or Google, and did the fix work?
-- What changed on a site, kept as it was seen, so a later fall can be laid beside it
CREATE TABLE diagnosis_events (
  id         INTEGER PRIMARY KEY,
  project_id INTEGER NOT NULL,
  at         TEXT NOT NULL,
  kind       TEXT NOT NULL,               -- robots | noindex | blocked | unlisted | back | held …
  path       TEXT NOT NULL DEFAULT '',
  text       TEXT NOT NULL,               -- in plain words, as shown
  good       INTEGER NOT NULL DEFAULT 0   -- put right, rather than broken
);
CREATE INDEX diagnosis_events_project ON diagnosis_events (project_id, at);
-- One row a fix: from the day a check saw the problem gone to what it did for visitors
CREATE TABLE diagnosis_proofs (
  project_id INTEGER NOT NULL,
  issue      TEXT NOT NULL,               -- A2 …
  fixed_at   TEXT NOT NULL,
  marked_at  TEXT,
  marked_by  TEXT NOT NULL DEFAULT '',    -- person | agent
  pages      TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(pages)),
  state      TEXT NOT NULL DEFAULT 'proving', -- proving | proven | changed | worse | mixed | no_change | too_few | done | removed | back
  google_at  TEXT,                        -- Google read a fixed page after the fix
  outcome    TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(outcome)),
  looked_at  TEXT,
  answered_at TEXT,                       -- when there was first a result to tell
  closed_at  TEXT,
  PRIMARY KEY (project_id, issue, fixed_at)
);
CREATE INDEX diagnosis_proofs_open ON diagnosis_proofs (project_id, closed_at);
-- the pages a problem was on, so its proof knows which to watch once it is gone
ALTER TABLE diagnosis_issues ADD COLUMN pages TEXT NOT NULL DEFAULT '[]';
-- each run's four stages, so a week can be compared with the one before
ALTER TABLE diagnosis_runs ADD COLUMN stages TEXT NOT NULL DEFAULT '';
