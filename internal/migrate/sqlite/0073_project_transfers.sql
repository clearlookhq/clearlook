-- 0073_project_transfers.sql: moving a site to another organisation with all its data (Databuddy
-- PRD DD-9). An owner or admin of the site's organisation makes a link (kept as a hash, 7 days);
-- an owner or admin of the receiving organisation accepts it. One open link per project.
CREATE TABLE project_transfers (
  id          TEXT PRIMARY KEY,
  project_id  INTEGER NOT NULL,
  token_hash  TEXT NOT NULL UNIQUE,
  from_org    INTEGER NOT NULL,
  created_by  INTEGER NOT NULL,
  created_at  TEXT NOT NULL,
  expires_at  TEXT NOT NULL,
  to_org      INTEGER,
  accepted_by INTEGER,
  accepted_at TEXT,
  cancelled_at TEXT
);
CREATE INDEX project_transfers_project ON project_transfers (project_id);
