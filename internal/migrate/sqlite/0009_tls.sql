-- 0009_tls.sql: certificates live in meta.db so backups carry them (32.11.4)
CREATE TABLE tls_store (
  key      TEXT PRIMARY KEY,
  value    BLOB NOT NULL,
  modified TEXT NOT NULL
);
CREATE TABLE tls_locks (
  name    TEXT PRIMARY KEY,
  expires TEXT NOT NULL
);
-- what happened last for each name, shown beside custom domains
CREATE TABLE tls_status (
  hostname   TEXT PRIMARY KEY,
  state      TEXT NOT NULL,   -- issuing | ready | failed
  error      TEXT,
  updated_at TEXT NOT NULL
);
