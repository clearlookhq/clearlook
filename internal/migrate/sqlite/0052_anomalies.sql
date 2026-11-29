-- 0052_anomalies.sql: Clearlook flags it before anyone asks (AI agents PRD 2.5, R5). Plain statistics,
-- no AI: an hour that differs from the same hour of the same weekday over the last four weeks.
CREATE TABLE anomalies (
  id          TEXT PRIMARY KEY,                 -- a_...
  project_id  INTEGER NOT NULL REFERENCES projects(id),
  metric      TEXT NOT NULL,                    -- visitors | errors | conversion:<goal id>
  label       TEXT NOT NULL,                    -- what people read: "Visitors", "Sign up conversion"
  direction   TEXT NOT NULL CHECK (direction IN ('up','down')),
  window_from TEXT NOT NULL,
  window_to   TEXT NOT NULL,
  expected    REAL NOT NULL,
  actual      REAL NOT NULL,
  score       REAL NOT NULL,                    -- how unusual, in standard deviations
  summary     TEXT NOT NULL,                    -- written here from numbers; never visitor text
  status      TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','closed')),
  created_at  TEXT NOT NULL
);
CREATE INDEX anomalies_project ON anomalies (project_id, created_at);
