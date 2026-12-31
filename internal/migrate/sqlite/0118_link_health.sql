-- 0118 (SQLite): the daily link health check keeps its latest answer per app and per link (Deep Links PRD DL-26).
CREATE TABLE link_health_checks (
  project_id         INTEGER NOT NULL,
  subject            TEXT NOT NULL,       -- app:<app id> | link:<link id>
  checked_at         TEXT NOT NULL,
  state              TEXT NOT NULL,       -- ok | fail | wait (couldn't tell this time)
  destination_status TEXT,                -- links: the destination and fallback pages
  store_status       TEXT,                -- apps: the Google Play and App Store pages
  aasa_status        TEXT,                -- apps: apple-app-site-association
  assetlinks_status  TEXT,                -- apps: assetlinks.json
  checks_json        TEXT NOT NULL,       -- every check with the fix, in words
  failing_since      TEXT,
  PRIMARY KEY (project_id, subject)
);
