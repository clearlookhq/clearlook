-- 0069_pagerduty.sql: alerts to PagerDuty (Databuddy PRD DD-6), by its Events API v2 integration
-- key (sealed like every channel secret). SQLite cannot alter a CHECK, so the table is rebuilt.
CREATE TABLE notify_channels_new (
  id            TEXT PRIMARY KEY,
  project_id    INTEGER NOT NULL REFERENCES projects(id),
  kind          TEXT NOT NULL CHECK (kind IN ('email','slack_webhook','discord','teams','google_chat','telegram_bot','webhook','ntfy','push','pagerduty')),
  name          TEXT NOT NULL,
  config_json   TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(config_json)),
  secret_enc    BLOB,
  min_severity  TEXT NOT NULL DEFAULT 'warning' CHECK (min_severity IN ('critical','warning','info')),
  status        TEXT NOT NULL DEFAULT 'ok' CHECK (status IN ('ok','failing','disabled')),
  failing_since TEXT,
  last_error    TEXT,
  last_sent_at  TEXT,
  created_at    TEXT NOT NULL,
  updated_at    TEXT NOT NULL
);
INSERT INTO notify_channels_new SELECT id, project_id, kind, name, config_json, secret_enc, min_severity, status, failing_since, last_error, last_sent_at, created_at, updated_at FROM notify_channels;
DROP TABLE notify_channels;
ALTER TABLE notify_channels_new RENAME TO notify_channels;
