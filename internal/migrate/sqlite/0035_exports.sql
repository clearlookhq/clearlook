-- 0035_exports.sql: "Export my data" (PRD 34.4.5, RP-30): one zip of everything a team holds,
-- made in the background and kept for 7 days.
CREATE TABLE data_exports (
  id              TEXT PRIMARY KEY,           -- exp_
  organisation_id INTEGER NOT NULL REFERENCES organisations(id),
  requested_by    INTEGER REFERENCES users(id),
  status          TEXT NOT NULL DEFAULT 'running' CHECK (status IN ('running','done','failed')),
  bytes           INTEGER NOT NULL DEFAULT 0,
  error           TEXT,
  created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  finished_at     TEXT,
  expires_at      TEXT NOT NULL
);
CREATE INDEX data_exports_org ON data_exports (organisation_id, created_at);
