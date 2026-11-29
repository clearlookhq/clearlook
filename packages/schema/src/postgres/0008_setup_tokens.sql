-- 0008_setup_tokens.sql : one-time links for the first owner on a production install (PRD 19.1 step 10).
-- Made by `platformctl setup-link`, valid 24 hours, used once. Only the hash is kept.
CREATE TABLE IF NOT EXISTS setup_tokens (
  token_hash  text PRIMARY KEY,
  created_at  timestamptz NOT NULL DEFAULT now(),
  expires_at  timestamptz NOT NULL,
  used_at     timestamptz
);
