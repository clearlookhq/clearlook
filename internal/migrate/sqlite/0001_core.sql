-- 0001_core.sql (SQLite, tiny mode). Mirrors the Postgres tables of PRD 7.3 one for one, so
-- `platform migrate --to=scale` is a copy, not a transform (PRD 32.6.3). Mapping: bigserial →
-- INTEGER PRIMARY KEY, jsonb → TEXT (json_valid), timestamptz → TEXT RFC 3339 UTC, arrays → JSON
-- arrays, citext → TEXT COLLATE NOCASE, bytea → BLOB.

CREATE TABLE organisations (
  id            INTEGER PRIMARY KEY,
  name          TEXT NOT NULL,
  slug          TEXT UNIQUE NOT NULL,
  data_region   TEXT NOT NULL DEFAULT 'self-hosted',
  settings      TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(settings)),
  enforce_sso   INTEGER NOT NULL DEFAULT 0,
  created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  updated_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

CREATE TABLE projects (
  id                    INTEGER PRIMARY KEY,
  organisation_id       INTEGER NOT NULL REFERENCES organisations(id),
  name                  TEXT NOT NULL,
  timezone              TEXT NOT NULL DEFAULT 'UTC',
  tracking_mode_default TEXT NOT NULL DEFAULT 'consent_free' CHECK (tracking_mode_default IN ('consent_free','identified')),
  store_ip              INTEGER NOT NULL DEFAULT 0,
  transfer_basis        TEXT,
  default_member_role   TEXT NOT NULL DEFAULT 'viewer' CHECK (default_member_role IN ('none','viewer','editor')),
  settings              TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(settings)),
  created_at            TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  updated_at            TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

CREATE TABLE environments (
  id          INTEGER PRIMARY KEY,
  project_id  INTEGER NOT NULL REFERENCES projects(id),
  name        TEXT NOT NULL,
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  UNIQUE (project_id, name)
);

CREATE TABLE users (
  id                INTEGER PRIMARY KEY,
  email             TEXT COLLATE NOCASE UNIQUE NOT NULL,
  name              TEXT,
  password_hash     TEXT,
  is_instance_admin INTEGER NOT NULL DEFAULT 0,
  email_verified_at TEXT,
  last_login_at     TEXT,
  profile           TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(profile)),
  created_at        TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  updated_at        TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

CREATE TABLE roles (
  id              INTEGER PRIMARY KEY,
  organisation_id INTEGER REFERENCES organisations(id),
  name            TEXT NOT NULL,
  permissions     TEXT NOT NULL DEFAULT '[]'
);
INSERT INTO roles (organisation_id, name, permissions) VALUES
  (NULL, 'owner', '["*"]'),
  (NULL, 'admin', '["members:write","settings:write","projects:write","keys:write","audit:read"]'),
  (NULL, 'member', '[]');

CREATE TABLE memberships (
  user_id         INTEGER NOT NULL REFERENCES users(id),
  organisation_id INTEGER NOT NULL REFERENCES organisations(id),
  role_id         INTEGER NOT NULL REFERENCES roles(id),
  created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  PRIMARY KEY (user_id, organisation_id)
);

CREATE TABLE project_roles (
  project_id  INTEGER NOT NULL REFERENCES projects(id),
  user_id     INTEGER NOT NULL REFERENCES users(id),
  role        TEXT NOT NULL CHECK (role IN ('admin','editor','viewer')),
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  PRIMARY KEY (project_id, user_id)
);

CREATE TABLE api_keys (
  id              INTEGER PRIMARY KEY,
  project_id      INTEGER REFERENCES projects(id),
  organisation_id INTEGER REFERENCES organisations(id),
  kind            TEXT NOT NULL CHECK (kind IN ('write','secret','sentry_dsn','flags_read','personal','service')),
  name            TEXT,
  prefix          TEXT NOT NULL,
  key_hash        BLOB NOT NULL UNIQUE,
  scopes          TEXT NOT NULL DEFAULT '[]',
  project_ids     TEXT,
  allowed_origins TEXT,
  created_by      INTEGER REFERENCES users(id),
  last_used_at    TEXT,
  expires_at      TEXT,
  revoked_at      TEXT,
  rotated_from    INTEGER REFERENCES api_keys(id),
  created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

CREATE TABLE sessions (
  id            BLOB PRIMARY KEY,           -- sha256 of the cookie token
  user_id       INTEGER NOT NULL REFERENCES users(id),
  ip            TEXT,
  user_agent    TEXT,
  method        TEXT NOT NULL DEFAULT 'password',
  last_seen_at  TEXT NOT NULL,
  expires_at    TEXT NOT NULL,
  revoked_at    TEXT,
  created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX sessions_user ON sessions (user_id) WHERE revoked_at IS NULL;

CREATE TABLE auth_tokens (
  token_hash      BLOB PRIMARY KEY,
  kind            TEXT NOT NULL CHECK (kind IN ('verify','reset','invite')),
  user_id         INTEGER REFERENCES users(id),
  email           TEXT COLLATE NOCASE,
  organisation_id INTEGER REFERENCES organisations(id),
  org_role        TEXT,
  project_roles   TEXT NOT NULL DEFAULT '{}',
  invited_by      INTEGER REFERENCES users(id),
  expires_at      TEXT NOT NULL,
  used_at         TEXT,
  created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

CREATE TABLE login_attempts (
  id     INTEGER PRIMARY KEY,
  email  TEXT COLLATE NOCASE,
  ip     TEXT,
  ok     INTEGER NOT NULL,
  at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX login_attempts_recent ON login_attempts (at);

CREATE TABLE setup_tokens (
  token_hash  TEXT PRIMARY KEY,
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  expires_at  TEXT NOT NULL,
  used_at     TEXT
);

-- identity source of truth (PRD 7.4)
CREATE TABLE device_user_links (
  project_id  INTEGER NOT NULL,
  environment TEXT NOT NULL,
  device_id   TEXT NOT NULL,
  user_id     TEXT NOT NULL,
  linked_at   TEXT NOT NULL,
  source      TEXT NOT NULL DEFAULT 'identify',
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  PRIMARY KEY (project_id, environment, device_id, user_id)
);

CREATE TABLE user_aliases (
  id            INTEGER PRIMARY KEY,
  project_id    INTEGER NOT NULL,
  environment   TEXT NOT NULL,
  from_user_id  TEXT NOT NULL,
  to_user_id    TEXT NOT NULL,
  created_by    INTEGER,
  deleted_at    TEXT,
  created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE UNIQUE INDEX user_aliases_live ON user_aliases (project_id, environment, from_user_id) WHERE deleted_at IS NULL;

-- the daily salt for consent-free visitor ids; deleted within a day of rotating (PRD 9.5, PR-02)
CREATE TABLE visitor_salts (
  day   TEXT PRIMARY KEY,
  salt  BLOB NOT NULL
);

-- one row per batch-log record, written with it (PRD 32.6.6)
CREATE TABLE batch_log_index (
  batch_id     TEXT PRIMARY KEY,
  project_id   INTEGER NOT NULL,
  environment  TEXT NOT NULL,
  location     TEXT NOT NULL,
  item_count   INTEGER NOT NULL,
  received_at  TEXT NOT NULL,
  processed_at TEXT
);
CREATE INDEX batch_log_waiting ON batch_log_index (received_at) WHERE processed_at IS NULL;
