-- 0097_support_access.sql: the server's operator no longer sees every team (2026-12-08). To help a
-- customer, the operator grants themself time-limited access to that one team from a shell on the
-- server (`platform support grant`); each grant and its end are in the audit log.
CREATE TABLE support_access (
  id              INTEGER PRIMARY KEY,
  organisation_id INTEGER NOT NULL REFERENCES organisations(id) ON DELETE CASCADE,
  user_id         INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  reason          TEXT NOT NULL,
  granted_at      TEXT NOT NULL,
  expires_at      TEXT NOT NULL,
  ended_at        TEXT
);
CREATE INDEX support_access_live ON support_access (user_id, organisation_id) WHERE ended_at IS NULL;
