-- 0123 (SQLite): tested suggestions (Deep Links PRD A9, DL-44). A suggestion to send one tap source
-- another way (the landing page first, or straight to the app or store) runs as an A/B test with
-- stop rules; a person starts it, and applies the winner.
CREATE TABLE link_tests (
  id           TEXT PRIMARY KEY,
  project_id   INTEGER NOT NULL,
  app_id       TEXT NOT NULL,
  platform     TEXT NOT NULL DEFAULT 'android',
  source       TEXT NOT NULL,                -- an in-app browser (instagram) or a browser (chrome)
  source_name  TEXT NOT NULL,
  control      TEXT NOT NULL CHECK (control IN ('landing', 'store')),  -- the path taps take now
  variant      TEXT NOT NULL CHECK (variant IN ('landing', 'store')),  -- the path to try
  state        TEXT NOT NULL CHECK (state IN ('suggested', 'running', 'won', 'no_difference', 'split_off', 'stopped', 'applied', 'undone', 'dismissed')),
  reason       TEXT NOT NULL,                -- why it was suggested, with the numbers
  winner       TEXT,                         -- landing | store, once a test has one
  result_json  TEXT,                         -- each path's people, installs and rate; lift, range, chance
  created_at   TEXT NOT NULL,
  started_at   TEXT,
  ended_at     TEXT,
  decided_at   TEXT,
  decided_by   INTEGER,
  updated_at   TEXT NOT NULL
);
CREATE INDEX link_tests_project ON link_tests(project_id, state);
-- one live test or applied change per app, phone and source
CREATE UNIQUE INDEX link_tests_live ON link_tests(project_id, app_id, platform, source) WHERE state IN ('suggested', 'running', 'won', 'applied');
