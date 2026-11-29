-- 0011_admin.sql: single sign-on providers, the identities they vouch for, and the erasure ledger
-- (PRD 17.2, 7.6), ported from the Node server's Postgres tables.
CREATE TABLE oidc_providers (
  id                INTEGER PRIMARY KEY,
  organisation_id   INTEGER NOT NULL REFERENCES organisations(id),
  name              TEXT NOT NULL,
  issuer            TEXT NOT NULL,
  client_id         TEXT NOT NULL,
  client_secret_enc BLOB,
  domains           TEXT NOT NULL DEFAULT '[]',
  default_role      TEXT NOT NULL DEFAULT 'member' CHECK (default_role IN ('admin','member')),
  role_rules        TEXT NOT NULL DEFAULT '[]',
  enabled           INTEGER NOT NULL DEFAULT 1,
  created_at        TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  updated_at        TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

CREATE TABLE user_identities (
  provider_id INTEGER NOT NULL REFERENCES oidc_providers(id),
  subject     TEXT NOT NULL,
  user_id     INTEGER NOT NULL REFERENCES users(id),
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  PRIMARY KEY (provider_id, subject)
);

-- the ledger: kept after the data is gone, and replayed after a restore
CREATE TABLE deletion_requests (
  id                INTEGER PRIMARY KEY,
  project_id        INTEGER NOT NULL,
  environment       TEXT NOT NULL,
  subject_kind      TEXT NOT NULL CHECK (subject_kind IN ('user_id','device_id','email')),
  subject           TEXT NOT NULL,
  target            TEXT NOT NULL DEFAULT '{"user_ids":[],"device_ids":[]}',
  block_future      INTEGER NOT NULL DEFAULT 0,
  status            TEXT NOT NULL DEFAULT 'received' CHECK (status IN ('received','hidden','purged','verified','failed')),
  counts            TEXT NOT NULL DEFAULT '{}',
  error             TEXT,
  requested_by      INTEGER,
  requested_by_name TEXT,
  created_at        TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  hidden_at         TEXT,
  purged_at         TEXT,
  verified_at       TEXT
);
CREATE INDEX deletion_requests_project ON deletion_requests (project_id, id);

-- ids whose new events are dropped for 30 days after an erasure that asked for it
CREATE TABLE erasure_blocks (
  project_id INTEGER NOT NULL,
  id         TEXT NOT NULL,
  until      TEXT NOT NULL,
  PRIMARY KEY (project_id, id)
);
