-- 0016_shares.sql: read-only links to a project's web analytics (PRD 9.12, WA-28)
CREATE TABLE web_shares (
  id            TEXT PRIMARY KEY,                 -- shr_...
  project_id    INTEGER NOT NULL REFERENCES projects(id),
  token         TEXT NOT NULL UNIQUE,             -- 128 random bits, URL-safe base64
  name          TEXT NOT NULL,
  password_hash TEXT,                             -- Argon2id; NULL = public
  created_by    INTEGER REFERENCES users(id),
  created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  revoked_at    TEXT
);
CREATE INDEX web_shares_project ON web_shares (project_id) WHERE revoked_at IS NULL;
