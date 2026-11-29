-- 0029_retention.sql: retention rules and bulk deletions (PRD 7.6, 7.7; DM-20, DM-21)

-- how long each kind of data is kept, per project; days NULL keeps it forever
CREATE TABLE retention_rules (
  project_id  INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  kind        TEXT NOT NULL CHECK (kind IN ('events','events_filter','errors','bots')),
  days        INTEGER CHECK (days IS NULL OR days BETWEEN 1 AND 3650),
  events      TEXT NOT NULL DEFAULT '[]',   -- events_filter: which event names
  updated_by  INTEGER REFERENCES users(id) ON DELETE SET NULL,
  updated_at  TEXT NOT NULL,
  PRIMARY KEY (project_id, kind)
);

-- projects that already exist keep everything they hold until someone sets a rule: the PRD's
-- 90-day defaults for errors and bot hits apply to projects made from now on, so an upgrade never
-- quietly deletes data
INSERT INTO retention_rules (project_id, kind, days, updated_at)
  SELECT id, 'errors', NULL, strftime('%Y-%m-%dT%H:%M:%fZ','now') FROM projects;
INSERT INTO retention_rules (project_id, kind, days, updated_at)
  SELECT id, 'bots', NULL, strftime('%Y-%m-%dT%H:%M:%fZ','now') FROM projects;

-- every deletion, by a person (bulk) or by the nightly rules (retention): what, how many, verified
CREATE TABLE data_deletions (
  id                INTEGER PRIMARY KEY,
  project_id        INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  kind              TEXT NOT NULL CHECK (kind IN ('bulk','retention')),
  description       TEXT NOT NULL,
  filter            TEXT NOT NULL DEFAULT '{}',
  status            TEXT NOT NULL DEFAULT 'received' CHECK (status IN ('received','deleting','verified','failed')),
  expected          INTEGER,
  counts            TEXT NOT NULL DEFAULT '{}',
  error             TEXT,
  requested_by      INTEGER,
  requested_by_name TEXT,
  created_at        TEXT NOT NULL,
  finished_at       TEXT
);
CREATE INDEX data_deletions_project ON data_deletions(project_id, created_at);

-- when the nightly rules last ran for a project
CREATE TABLE retention_runs (
  project_id  INTEGER PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
  ran_at      TEXT NOT NULL,
  local_day   TEXT NOT NULL
);
