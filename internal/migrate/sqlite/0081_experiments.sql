-- 0081_experiments.sql: experiments (feature flags PRD FX-10, FX-12, FX-13; main PRD EX-01 to
-- EX-05, EX-17 to EX-21, EX-25, EX-28). An experiment is a flag with a question: its metrics are
-- JSON ({kind: event | goal | revenue, event, goal_id, name}); each analysis is kept as a snapshot
-- with the engine version, so the results page loads even when a refresh fails.
CREATE TABLE experiments (
  id              TEXT PRIMARY KEY,
  project_id      INTEGER NOT NULL,
  flag_id         TEXT NOT NULL,
  name            TEXT NOT NULL,
  hypothesis      TEXT NOT NULL DEFAULT '',
  control         TEXT NOT NULL,
  primary_metric  TEXT NOT NULL,
  secondary       TEXT NOT NULL DEFAULT '[]',
  guardrails      TEXT NOT NULL DEFAULT '[]',
  min_effect      REAL NOT NULL DEFAULT 0.05,
  status          TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'running', 'ended', 'archived')),
  started_at      TEXT,
  ended_at        TEXT,
  decision        TEXT,
  decision_note   TEXT NOT NULL DEFAULT '',
  remove_by       TEXT,
  refreshed_at    TEXT,
  created_by      INTEGER,
  created_at      TEXT NOT NULL,
  updated_at      TEXT NOT NULL
);
CREATE INDEX experiments_project ON experiments(project_id, status);
CREATE UNIQUE INDEX experiments_one_live_per_flag ON experiments(flag_id) WHERE status IN ('draft', 'running');

CREATE TABLE experiment_results (
  experiment_id   TEXT NOT NULL REFERENCES experiments(id) ON DELETE CASCADE,
  computed_at     TEXT NOT NULL,
  engine          TEXT NOT NULL,
  result          TEXT NOT NULL,
  PRIMARY KEY (experiment_id, computed_at)
);
