-- 0002_uptime.sql (SQLite): uptime monitoring definitions and state (PRD 26.10). Raw checks live in
-- the event store (duckdb/0002_uptime.sql); outages and state live here.
CREATE TABLE monitors (
  id              TEXT PRIMARY KEY,            -- mon_ + 16 chars
  project_id      INTEGER NOT NULL REFERENCES projects(id),
  name            TEXT NOT NULL,
  type            TEXT NOT NULL CHECK (type IN ('http','api','tcp','ping','dns','udp','ssl','domain','heartbeat','browser')),
  target          TEXT NOT NULL,
  config          TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(config)),
  interval_s      INTEGER NOT NULL DEFAULT 60,
  timeout_ms      INTEGER NOT NULL DEFAULT 10000,
  retries         INTEGER NOT NULL DEFAULT 2,
  degraded_ms     INTEGER,
  probe_policy    TEXT NOT NULL DEFAULT 'all',
  probe_ids       TEXT,
  origin          TEXT NOT NULL DEFAULT 'manual' CHECK (origin IN ('manual','setup','auto_hostname','bulk','import','api')),
  group_id        TEXT,
  tags            TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(tags)),
  paused          INTEGER NOT NULL DEFAULT 0,
  created_at      TEXT NOT NULL,
  updated_at      TEXT NOT NULL
);
CREATE INDEX monitors_project ON monitors(project_id, paused);

CREATE TABLE monitor_state (
  monitor_id       TEXT PRIMARY KEY REFERENCES monitors(id) ON DELETE CASCADE,
  status           TEXT NOT NULL CHECK (status IN ('pending','up','degraded','suspect','down','paused','maintenance')),
  since            TEXT NOT NULL,
  last_check_at    TEXT,
  last_ms          INTEGER,
  consecutive_fail INTEGER NOT NULL DEFAULT 0,
  consecutive_ok   INTEGER NOT NULL DEFAULT 0,
  last_error       TEXT,
  cert_expires_at  TEXT,
  domain_expires_at TEXT,
  next_due_at      TEXT,
  alerted_expiry   TEXT NOT NULL DEFAULT '[]'  -- thresholds already sent (30, 14, 7, 1 days), so each goes once
);

CREATE TABLE heartbeat_tokens (
  token_hash      BLOB PRIMARY KEY,
  monitor_id      TEXT NOT NULL REFERENCES monitors(id) ON DELETE CASCADE,
  created_at      TEXT NOT NULL,
  revoked_at      TEXT
);

CREATE TABLE uptime_outages (
  id              TEXT PRIMARY KEY,
  monitor_id      TEXT NOT NULL REFERENCES monitors(id) ON DELETE CASCADE,
  started_at      TEXT NOT NULL,
  confirmed_at    TEXT NOT NULL,
  ended_at        TEXT,
  cause           TEXT NOT NULL,
  summary         TEXT NOT NULL,
  evidence        TEXT NOT NULL DEFAULT '{}',
  incident_id     TEXT,
  false_alarm     INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX outages_monitor ON uptime_outages(monitor_id, started_at);

CREATE TABLE maintenance_windows (
  id                 TEXT PRIMARY KEY,
  project_id         INTEGER NOT NULL,
  title              TEXT NOT NULL,
  starts_at          TEXT NOT NULL,
  ends_at            TEXT NOT NULL,
  repeat_rule        TEXT,
  timezone           TEXT NOT NULL DEFAULT 'UTC',
  scope              TEXT NOT NULL DEFAULT '{}',
  show_on_status     INTEGER NOT NULL DEFAULT 1,
  notify_subscribers INTEGER NOT NULL DEFAULT 1,
  ended_early_at     TEXT
);
