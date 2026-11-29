-- 0026_cohorts.sql: saved sets of people (PRD 10.8). static: members given once (a list or a CSV);
-- dynamic: rules recalculated on save, on request and every hour. status says where the
-- calculation is, and a calculation never stays 'calculating' past its limit.
CREATE TABLE cohorts (
  id            INTEGER PRIMARY KEY,
  project_id    INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  name          TEXT NOT NULL,
  kind          TEXT NOT NULL CHECK (kind IN ('static','dynamic')),
  def           TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(def)),
  status        TEXT NOT NULL DEFAULT 'ready' CHECK (status IN ('ready','calculating','error')),
  error         TEXT NOT NULL DEFAULT '',
  members       INTEGER NOT NULL DEFAULT 0,
  calculated_at TEXT,
  started_at    TEXT,
  created_by    INTEGER REFERENCES users(id) ON DELETE SET NULL,
  created_at    TEXT NOT NULL,
  updated_at    TEXT NOT NULL,
  deleted_at    TEXT
);
CREATE INDEX cohorts_project ON cohorts(project_id) WHERE deleted_at IS NULL;
