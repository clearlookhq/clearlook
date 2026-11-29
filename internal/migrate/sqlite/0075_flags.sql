-- 0075_flags.sql: feature flags (feature flags PRD FX-1, main PRD FF-01 to FF-09, FF-41 to FF-45).
-- A flag's salt is fixed at creation (renames keep everyone's variant); rules, variants and
-- prerequisites are JSON in the shapes the ruleset carries. Every change is kept, with who, how
-- and a before/after, so the flag page can show history and revert. The project's ruleset version
-- goes up on each publish.
CREATE TABLE flags (
  id              TEXT PRIMARY KEY,
  project_id      INTEGER NOT NULL,
  key             TEXT NOT NULL,
  name            TEXT NOT NULL DEFAULT '',
  description     TEXT NOT NULL DEFAULT '',
  salt            TEXT NOT NULL,
  kind            TEXT NOT NULL CHECK (kind IN ('boolean', 'multivariate', 'config')),
  enabled         INTEGER NOT NULL DEFAULT 0,
  variants        TEXT NOT NULL DEFAULT '[]',
  default_variant TEXT NOT NULL DEFAULT '',
  bucket_by       TEXT NOT NULL DEFAULT 'device' CHECK (bucket_by IN ('device', 'account')),
  rules           TEXT NOT NULL DEFAULT '[]',
  prerequisites   TEXT NOT NULL DEFAULT '[]',
  sample_rate     REAL NOT NULL DEFAULT 1,
  killed_at       TEXT,
  kill_reason     TEXT,
  archived_at     TEXT,
  version         INTEGER NOT NULL DEFAULT 1,
  created_by      INTEGER,
  created_at      TEXT NOT NULL,
  updated_at      TEXT NOT NULL,
  UNIQUE (project_id, key)
);
CREATE TABLE flag_changes (
  id         INTEGER PRIMARY KEY,
  flag_id    TEXT NOT NULL,
  project_id INTEGER NOT NULL,
  at         TEXT NOT NULL,
  user_id    INTEGER,
  source     TEXT NOT NULL DEFAULT 'app', -- app | api | mcp | schedule
  summary    TEXT NOT NULL DEFAULT '',
  comment    TEXT NOT NULL DEFAULT '',
  before     TEXT,
  after      TEXT
);
CREATE INDEX flag_changes_flag ON flag_changes (flag_id, id);
CREATE TABLE flag_rulesets (
  project_id   INTEGER PRIMARY KEY,
  version      INTEGER NOT NULL DEFAULT 0,
  published_at TEXT NOT NULL
);
