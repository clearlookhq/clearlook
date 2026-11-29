-- 0003_notify.sql (SQLite): the notification hub (PRD 28.3, 28.16), v0.1 slice: shared channels,
-- alerts with dedup and reopen, the delivery log with retries, and signed action links.
CREATE TABLE notify_channels (
  id            TEXT PRIMARY KEY,                -- nch_...
  project_id    INTEGER NOT NULL REFERENCES projects(id),
  kind          TEXT NOT NULL CHECK (kind IN ('email','slack_webhook','discord','teams','google_chat','telegram_bot','webhook','ntfy')),
  name          TEXT NOT NULL,
  config_json   TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(config_json)),  -- non-secret settings
  secret_enc    BLOB,                            -- the URL, token or signing secret, sealed with the instance key
  min_severity  TEXT NOT NULL DEFAULT 'warning' CHECK (min_severity IN ('critical','warning','info')),
  status        TEXT NOT NULL DEFAULT 'ok' CHECK (status IN ('ok','failing','disabled')),
  failing_since TEXT,
  last_error    TEXT,
  last_sent_at  TEXT,
  created_at    TEXT NOT NULL,
  updated_at    TEXT NOT NULL
);

CREATE TABLE alerts (
  id            TEXT PRIMARY KEY,                -- alt_...
  project_id    INTEGER NOT NULL,
  source        TEXT NOT NULL,                   -- uptime | errors | analytics | security | platform
  source_ref    TEXT,                            -- the monitor, issue or rule it came from
  dedup_key     TEXT NOT NULL,
  severity      TEXT NOT NULL CHECK (severity IN ('critical','warning','info')),
  status        TEXT NOT NULL CHECK (status IN ('triggered','acknowledged','resolved')),
  title         TEXT NOT NULL,
  summary       TEXT,
  links_json    TEXT NOT NULL DEFAULT '{}',
  count         INTEGER NOT NULL DEFAULT 1,
  first_at      TEXT NOT NULL,
  last_at       TEXT NOT NULL,
  ack_by        INTEGER, ack_at TEXT, ack_via TEXT,
  resolved_at   TEXT, resolve_reason TEXT,
  renotified    INTEGER NOT NULL DEFAULT 0,
  next_renotify_at TEXT,
  flapping      INTEGER NOT NULL DEFAULT 0,
  snoozed_until TEXT
);
CREATE UNIQUE INDEX alerts_open_key ON alerts(project_id, dedup_key) WHERE status <> 'resolved';
CREATE INDEX alerts_project ON alerts(project_id, last_at);

CREATE TABLE alert_events (
  id          TEXT PRIMARY KEY,
  alert_id    TEXT NOT NULL REFERENCES alerts(id) ON DELETE CASCADE,
  at          TEXT NOT NULL,
  kind        TEXT NOT NULL,   -- fired, refired, acked, resolved, reopened, snoozed, flapping, notified
  actor       TEXT,
  via         TEXT,
  detail_json TEXT
);
CREATE INDEX alert_events_alert ON alert_events(alert_id, at);

CREATE TABLE notifications (
  id              TEXT PRIMARY KEY,
  alert_id        TEXT,
  channel_id      TEXT,
  purpose         TEXT NOT NULL CHECK (purpose IN ('instant','reminder','update','test')),
  event           TEXT NOT NULL,                 -- alert.triggered | alert.resolved | ...
  status          TEXT NOT NULL CHECK (status IN ('queued','sent','failed','suppressed')),
  suppress_reason TEXT,
  attempts        INTEGER NOT NULL DEFAULT 0,
  next_attempt_at TEXT,
  provider_reply  TEXT,                          -- first 2 KB of what the provider said
  last_error      TEXT,
  created_at      TEXT NOT NULL,
  sent_at         TEXT
);
CREATE INDEX notifications_due ON notifications(next_attempt_at) WHERE status = 'queued';
CREATE INDEX notifications_alert ON notifications(alert_id);

-- one-time signed actions from a message: acknowledge or resolve without signing in
CREATE TABLE action_tokens (
  token_hash  BLOB PRIMARY KEY,
  alert_id    TEXT NOT NULL REFERENCES alerts(id) ON DELETE CASCADE,
  action      TEXT NOT NULL CHECK (action IN ('ack','resolve')),
  expires_at  TEXT NOT NULL,
  used_at     TEXT
);
