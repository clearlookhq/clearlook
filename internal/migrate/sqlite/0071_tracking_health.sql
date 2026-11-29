-- 0071_tracking_health.sql: tracking health (Databuddy PRD DD-7). Events refused because their
-- origin isn't allowed are counted per day and origin (never the event); origins can be muted
-- (preview domains, with *.example.com wildcards); each person chooses the tracking emails.
CREATE TABLE tracking_refusals (
  project_id INTEGER NOT NULL,
  day        TEXT NOT NULL,
  origin     TEXT NOT NULL,
  n          INTEGER NOT NULL DEFAULT 0,
  last_at    TEXT NOT NULL,
  PRIMARY KEY (project_id, day, origin)
);
CREATE TABLE tracking_muted (
  project_id INTEGER NOT NULL,
  origin     TEXT NOT NULL,   -- https://preview.example.com, or *.vercel.app
  created_at TEXT NOT NULL,
  PRIMARY KEY (project_id, origin)
);
ALTER TABLE checkup_prefs ADD COLUMN tracking INTEGER NOT NULL DEFAULT 1;
