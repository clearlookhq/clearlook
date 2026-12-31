-- 0089_install_heartbeats.sql: self-hosted installs' daily anonymous heartbeat (admin spec AD-9).
-- Filled only on the hosted service. One row per install per day; no address, domain or email.
CREATE TABLE install_heartbeats (
  install_id     TEXT NOT NULL,
  date           TEXT NOT NULL,
  version        TEXT NOT NULL DEFAULT '',
  commit_sha     TEXT NOT NULL DEFAULT '',
  host           TEXT NOT NULL DEFAULT 'other',
  uptime_days    INTEGER NOT NULL DEFAULT 0,
  sites          TEXT NOT NULL DEFAULT '0',
  events_per_day TEXT NOT NULL DEFAULT '0',
  users          TEXT NOT NULL DEFAULT '0',
  features       TEXT NOT NULL DEFAULT '[]',
  setup          TEXT NOT NULL DEFAULT 'ok',
  PRIMARY KEY (install_id, date)
);
CREATE INDEX install_heartbeats_date ON install_heartbeats (date);
