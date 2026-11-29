-- 0044_offload.sql: ingestion windows whose events left this server because the team's own copy
-- holds them (PRD 39.8, offload). Questions over those days read the copy's files (read-back).
CREATE TABLE offloaded_windows (
  project_id     INTEGER NOT NULL,
  window_start   TEXT NOT NULL,
  window_end     TEXT NOT NULL,
  destination_id INTEGER NOT NULL,
  run_id         TEXT NOT NULL,
  rows           INTEGER NOT NULL,
  offloaded_at   TEXT NOT NULL,
  PRIMARY KEY (project_id, window_start)
);
