-- 0014_push.sql: phone push through the PWA (PRD 28, IN-08). Web Push with VAPID; the keys live in
-- instance_settings (private key sealed). A "push" channel sends to the phones of the people it names.

-- notify_channels gains the "push" kind (SQLite cannot alter a CHECK, so the table is rebuilt)
CREATE TABLE notify_channels_new (
  id            TEXT PRIMARY KEY,
  project_id    INTEGER NOT NULL REFERENCES projects(id),
  kind          TEXT NOT NULL CHECK (kind IN ('email','slack_webhook','discord','teams','google_chat','telegram_bot','webhook','ntfy','push')),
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

-- one row per phone (or browser) that allowed notifications
CREATE TABLE push_subscriptions (
  id          INTEGER PRIMARY KEY,
  user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  endpoint    TEXT NOT NULL UNIQUE,
  p256dh      TEXT NOT NULL,
  auth        TEXT NOT NULL,
  device      TEXT NOT NULL DEFAULT 'Phone',
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  last_ok_at  TEXT,
  failures    INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX push_subscriptions_user ON push_subscriptions (user_id);

-- the QR code's one-time link: signs the phone in for 10 minutes' worth of setup
CREATE TABLE push_pairings (
  token_hash  BLOB PRIMARY KEY,
  user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  expires_at  TEXT NOT NULL,
  used_at     TEXT,
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
