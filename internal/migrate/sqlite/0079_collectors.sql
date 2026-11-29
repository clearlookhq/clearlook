-- 0079_collectors.sql: a site's own Cloudflare collector ("Your own Cloudflare" PRD 6.1). The
-- pairing key is sealed with the server key and never shown again; it signs every question the
-- dashboard asks the collector and checks events the collector passes on.
CREATE TABLE project_collectors (
  project_id   INTEGER PRIMARY KEY,
  url          TEXT NOT NULL,
  key_sealed   BLOB NOT NULL,
  version      TEXT NOT NULL DEFAULT '',
  connected_by INTEGER,
  connected_at TEXT NOT NULL
);
