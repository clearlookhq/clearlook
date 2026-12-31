-- 0098_diagnosis.sql: Clearlook Diagnosis (Diagnosis PRD, phase 1): why people aren't coming.
-- Checks are what was seen, issues are what to fix, runs are the verdicts (each with the version of
-- the public rules it used). Everything is per project, so deleting a site removes it all.
CREATE TABLE diagnosis_checks (
  project_id    INTEGER NOT NULL,
  check_id      TEXT NOT NULL,             -- A1 … O1, from internal/diagnosis/rules.yaml
  path          TEXT NOT NULL DEFAULT '',  -- '' for the whole site
  status        TEXT NOT NULL,             -- pass | fail | unknown | info
  source        TEXT NOT NULL,             -- clearlook_check | real_visitors | search_console | google_lab | google_field
  value         TEXT NOT NULL DEFAULT '',  -- what was seen, in a few words
  rules_version TEXT NOT NULL,
  checked_at    TEXT NOT NULL,
  PRIMARY KEY (project_id, check_id, path)
);
CREATE TABLE diagnosis_runs (
  id            INTEGER PRIMARY KEY,
  project_id    INTEGER NOT NULL,
  ran_at        TEXT NOT NULL,
  rules_version TEXT NOT NULL,
  state         TEXT NOT NULL,             -- problem | new_site | healthy | not_enough_data | …
  cause         TEXT NOT NULL DEFAULT '',  -- the issue behind a problem verdict
  report        TEXT NOT NULL CHECK (json_valid(report))
);
CREATE INDEX diagnosis_runs_project ON diagnosis_runs (project_id, ran_at);
CREATE TABLE diagnosis_issues (
  project_id  INTEGER NOT NULL,
  id          TEXT NOT NULL,               -- the check it comes from, e.g. A2
  status      TEXT NOT NULL DEFAULT 'open',-- open | fixed
  hidden      TEXT NOT NULL DEFAULT '',    -- '' | ignored | cant_change | wrong
  first_seen  TEXT NOT NULL,
  last_seen   TEXT NOT NULL,
  marked_at   TEXT,                        -- someone said it is fixed
  marked_by   TEXT NOT NULL DEFAULT '',    -- person | agent
  fixed_at    TEXT,                        -- a check saw the problem gone
  reopened_at TEXT,
  PRIMARY KEY (project_id, id)
);
CREATE TABLE diagnosis_feedback (
  id         INTEGER PRIMARY KEY,
  project_id INTEGER NOT NULL,
  cause      TEXT NOT NULL,                -- the verdict a person said isn't why
  note       TEXT NOT NULL DEFAULT '',
  user_id    INTEGER,
  created_at TEXT NOT NULL
);
CREATE INDEX diagnosis_feedback_project ON diagnosis_feedback (project_id);
-- what the watchers last saw, so a change is told once and only after it holds for two checks
CREATE TABLE diagnosis_watch (
  project_id INTEGER NOT NULL,
  key        TEXT NOT NULL,                -- noindex | robots | preview | ai:OAI-SearchBot …
  value      TEXT NOT NULL,                -- the settled state
  pending    TEXT NOT NULL DEFAULT '',     -- a different state seen once, waiting for a second look
  changed_at TEXT NOT NULL,
  alerted_at TEXT,
  intended   INTEGER NOT NULL DEFAULT 0,   -- the owner said this is on purpose
  PRIMARY KEY (project_id, key)
);
-- Google's own answers, kept a day, with their date (a source that fails shows its last answer)
CREATE TABLE diagnosis_cache (
  project_id INTEGER NOT NULL,
  key        TEXT NOT NULL,                -- psi:<url> | inspect:<url> | gsc
  body       TEXT NOT NULL,
  at         TEXT NOT NULL,
  PRIMARY KEY (project_id, key)
);
-- Google's confirmed search updates (status.search.google.com), for the chart markers
CREATE TABLE google_updates (
  id         TEXT PRIMARY KEY,
  title      TEXT NOT NULL,
  kind       TEXT NOT NULL,                -- Ranking | Serving | Indexing | Crawling
  started_at TEXT NOT NULL,
  ended_at   TEXT,
  url        TEXT NOT NULL
);
-- a crawler read whose address was in the operator's published list; the address itself is never kept
ALTER TABLE ai_reads ADD COLUMN verified INTEGER NOT NULL DEFAULT 0;
