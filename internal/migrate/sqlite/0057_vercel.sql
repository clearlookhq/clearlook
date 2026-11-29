-- 0057_vercel.sql: the Vercel integration (go-to-market PRD 8.1, R-3). An installation is one Vercel
-- account or team that added Clearlook; links say which Vercel project is which Clearlook project.
CREATE TABLE vercel_installations (
  configuration_id TEXT PRIMARY KEY,
  vercel_team_id   TEXT,
  user_id          INTEGER NOT NULL,
  organisation_id  INTEGER NOT NULL,
  token_sealed     BLOB NOT NULL,          -- the Vercel access token, sealed with the instance key
  created_at       TEXT NOT NULL,
  removed_at       TEXT
);
CREATE TABLE vercel_links (
  configuration_id  TEXT NOT NULL,
  vercel_project_id TEXT NOT NULL,
  vercel_project    TEXT NOT NULL,
  project_id        INTEGER NOT NULL,
  created_at        TEXT NOT NULL,
  PRIMARY KEY (configuration_id, vercel_project_id)
);
CREATE INDEX vercel_links_vercel ON vercel_links (vercel_project_id);
-- webhook events already handled, so a replay changes nothing (kept 1 day)
CREATE TABLE vercel_events (
  id          TEXT PRIMARY KEY,
  received_at TEXT NOT NULL
);
