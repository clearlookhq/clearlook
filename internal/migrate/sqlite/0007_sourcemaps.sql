-- 0007_sourcemaps.sql (SQLite): uploaded source maps (PRD 14.6), indexed by Debug ID and by
-- release + URL. The files live on disk at blobs/sourcemaps/{project}/{sha256}.map.
CREATE TABLE sourcemaps (
  id           TEXT PRIMARY KEY,
  project_id   INTEGER NOT NULL REFERENCES projects(id),
  debug_id     TEXT,
  release      TEXT NOT NULL DEFAULT '',
  url          TEXT NOT NULL DEFAULT '',     -- the minified file's URL, or ~/path to match any host
  file_name    TEXT NOT NULL,
  sha256       TEXT NOT NULL,
  size         INTEGER NOT NULL,
  sources      INTEGER NOT NULL DEFAULT 0,
  created_at   TEXT NOT NULL,
  last_used_at TEXT
);
CREATE UNIQUE INDEX sourcemaps_debug ON sourcemaps(project_id, debug_id) WHERE debug_id IS NOT NULL;
CREATE INDEX sourcemaps_release ON sourcemaps(project_id, release, url);
