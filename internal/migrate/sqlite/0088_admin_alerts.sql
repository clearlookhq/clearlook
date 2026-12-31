-- 0088_admin_alerts.sql: what /admin's alerts found (admin spec AD-8). One row per thing; red ones
-- remember when they were last sent (again every 12 hours while they last), and every row when it
-- cleared, so a restart never sends twice.
CREATE TABLE admin_alerts (
  key          TEXT PRIMARY KEY,
  level        TEXT NOT NULL,           -- red | amber
  title        TEXT NOT NULL,
  number       TEXT NOT NULL DEFAULT '',
  action       TEXT NOT NULL DEFAULT '',
  first_at     TEXT NOT NULL,
  last_sent_at TEXT,
  cleared_at   TEXT
);
