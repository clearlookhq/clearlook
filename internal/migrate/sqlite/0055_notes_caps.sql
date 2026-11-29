-- 0055_notes_caps.sql
-- chart notes ("Launched pricing page"), from the app or from an AI app (AI agents PRD 4.2, annotate)
CREATE TABLE chart_notes (
  id         TEXT PRIMARY KEY,
  project_id INTEGER NOT NULL,
  at         TEXT NOT NULL,      -- the moment the note marks, RFC 3339 UTC
  text       TEXT NOT NULL,
  source     TEXT NOT NULL,      -- app | ai
  created_by INTEGER,
  created_at TEXT NOT NULL,
  deleted_at TEXT
);
CREATE INDEX chart_notes_project ON chart_notes (project_id, at);
-- what each AI app declared it can do, for Settings > AI (AI agents PRD 7.3)
ALTER TABLE mcp_connections ADD COLUMN caps_json TEXT;
