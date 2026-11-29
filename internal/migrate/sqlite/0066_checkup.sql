-- 0066_checkup.sql: the weekly check-up and "something big" emails (Databuddy PRD PI-1, PI-2, PI-6).
-- Each person chooses per project; the token makes the one-click unsubscribe link in every email.
CREATE TABLE checkup_prefs (
  user_id    INTEGER NOT NULL,
  project_id INTEGER NOT NULL,
  weekly     INTEGER NOT NULL DEFAULT 1,
  big        INTEGER NOT NULL DEFAULT 1,
  token      TEXT NOT NULL UNIQUE,
  PRIMARY KEY (user_id, project_id)
);
-- what was sent: one weekly per project per ISO week; big news by anomaly, at most two a day
CREATE TABLE checkup_log (
  project_id INTEGER NOT NULL,
  kind       TEXT NOT NULL,   -- weekly | big
  key        TEXT NOT NULL,   -- 2026-W48, or the anomaly id
  sent_at    TEXT NOT NULL,
  PRIMARY KEY (project_id, kind, key)
);
