-- 0070_github_deploys.sql: deploys from GitHub (Databuddy PRD DD-6). Each project gets its own
-- webhook address and a signing secret Clearlook makes (sealed); GitHub signs every delivery with it
-- (X-Hub-Signature-256). Pushes to the default branch and successful deployments become releases.
CREATE TABLE github_hooks (
  project_id     INTEGER PRIMARY KEY,
  token          TEXT NOT NULL UNIQUE,
  secret_sealed  BLOB NOT NULL,
  repo           TEXT NOT NULL DEFAULT '',
  last_event_at  TEXT,
  last_error     TEXT,
  created_at     TEXT NOT NULL
);
