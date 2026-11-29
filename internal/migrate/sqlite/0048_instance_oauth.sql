-- 0048_instance_oauth.sql: this server's own sign-in apps with other services, set by its owner from
-- the app (PRD 39.4: a self-hoster brings their own Google OAuth client for Drive). The secret is
-- sealed with the instance key. Settings in the environment win over these.
CREATE TABLE instance_oauth (
  provider    TEXT PRIMARY KEY,   -- google
  client_id   TEXT NOT NULL,
  secret      BLOB NOT NULL,
  updated_by  INTEGER,
  updated_at  TEXT NOT NULL
);
