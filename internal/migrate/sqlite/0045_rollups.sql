-- 0045_rollups.sql: how far each project's events are rolled up into daily totals (imported_daily,
-- import_id 'rollup:native'), in which time zone. Days before rolled_until answer web totals from
-- the rollups, so they stay fast and work even when the team's copy cannot be read (PRD 39.8).
CREATE TABLE rollup_state (
  project_id   INTEGER NOT NULL,
  environment  TEXT NOT NULL,
  rolled_until TEXT NOT NULL, -- YYYY-MM-DD, first day NOT rolled
  tz           TEXT NOT NULL,
  updated_at   TEXT NOT NULL,
  PRIMARY KEY (project_id, environment)
);
