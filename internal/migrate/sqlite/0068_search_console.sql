-- 0068_search_console.sql: Google Search Console, read-only (Databuddy PRD DD-2). One connection
-- per project: the property it reads and a sealed refresh token for the webmasters.readonly scope.
CREATE TABLE gsc_connections (
  project_id     INTEGER PRIMARY KEY,
  site_url       TEXT NOT NULL DEFAULT '',
  email          TEXT NOT NULL DEFAULT '',
  refresh_sealed BLOB NOT NULL,
  connected_by   INTEGER,
  created_at     TEXT NOT NULL
);
