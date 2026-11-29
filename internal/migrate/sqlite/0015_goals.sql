-- 0015_goals.sql: web analytics goals (PRD 9.11, WA-21). Definitions only; conversions are counted
-- at query time, so a goal made today applies to all past data.
CREATE TABLE web_goals (
  id           TEXT PRIMARY KEY,                 -- gol_...
  project_id   INTEGER NOT NULL REFERENCES projects(id),
  name         TEXT NOT NULL,
  kind         TEXT NOT NULL CHECK (kind IN ('path','event')),
  match        TEXT NOT NULL,                    -- a path (* matches anything) or an event name
  prop_key     TEXT,                             -- event goals: an optional property that must equal prop_value
  prop_value   TEXT,
  revenue_prop TEXT,                             -- a property holding an amount, summed as revenue
  currency     TEXT,
  created_by   INTEGER REFERENCES users(id),
  created_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  deleted_at   TEXT
);
CREATE INDEX web_goals_project ON web_goals (project_id) WHERE deleted_at IS NULL;
