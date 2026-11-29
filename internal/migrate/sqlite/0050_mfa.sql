-- 0050_mfa.sql: a second step at sign-in (security PRD 4.1, B11).
--   totp        an authenticator app's secret, sealed with the instance key; pending until the first
--               code is typed, then on
--   recovery    ten one-time codes shown once when the app is turned on, kept only as hashes
--   tickets     the few minutes between the first step (password, email code) and the second
--   sessions    whether this session passed a second step (passkeys and SSO count by themselves),
--               and the country it signed in from, for the session list and new-sign-in emails
ALTER TABLE users ADD COLUMN totp_secret TEXT;
ALTER TABLE users ADD COLUMN totp_pending TEXT;
ALTER TABLE users ADD COLUMN totp_on_at TEXT;
ALTER TABLE users ADD COLUMN totp_last_step INTEGER NOT NULL DEFAULT 0; -- the last code used, never accepted twice

CREATE TABLE recovery_codes (
  id        INTEGER PRIMARY KEY,
  user_id   INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  code_hash BLOB NOT NULL,
  used_at   TEXT
);
CREATE INDEX recovery_codes_user ON recovery_codes (user_id);

CREATE TABLE mfa_tickets (
  token_hash BLOB PRIMARY KEY,
  user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  method     TEXT NOT NULL,
  tries      INTEGER NOT NULL DEFAULT 0,
  expires_at TEXT NOT NULL
);

ALTER TABLE sessions ADD COLUMN mfa INTEGER NOT NULL DEFAULT 0;
ALTER TABLE sessions ADD COLUMN country TEXT NOT NULL DEFAULT '';
