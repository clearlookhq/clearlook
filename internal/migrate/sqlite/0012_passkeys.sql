-- 0012_passkeys.sql: passkeys (WebAuthn) for signing in without a password
CREATE TABLE passkeys (
  id            INTEGER PRIMARY KEY,
  user_id       INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  user_handle   BLOB NOT NULL,          -- the random id the authenticator keeps for this person
  credential_id BLOB NOT NULL UNIQUE,
  credential    TEXT NOT NULL,          -- webauthn.Credential as JSON (public key, counter, flags)
  name          TEXT NOT NULL DEFAULT 'Passkey',
  created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  last_used_at  TEXT
);
CREATE INDEX passkeys_user ON passkeys (user_id);
CREATE INDEX passkeys_handle ON passkeys (user_handle);
