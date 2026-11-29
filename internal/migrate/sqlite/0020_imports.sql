-- 0020_imports.sql: history imports (PRD 9.13): one row per uploaded export
CREATE TABLE web_imports (
  id          TEXT PRIMARY KEY,                 -- imp_...
  project_id  INTEGER NOT NULL REFERENCES projects(id),
  source      TEXT NOT NULL,                    -- plausible
  file_name   TEXT NOT NULL,
  from_date   TEXT,
  to_date     TEXT,
  cutover     TEXT,                             -- days on or after this are left out (your own data starts here)
  rows        INTEGER NOT NULL DEFAULT 0,
  skipped     INTEGER NOT NULL DEFAULT 0,
  tables      TEXT NOT NULL DEFAULT '[]',
  created_by  INTEGER REFERENCES users(id),
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
