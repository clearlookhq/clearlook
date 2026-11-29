-- 0005_auth.sql : sign-in, sessions, roles and keys (PRD 17.1 to 17.5).
-- Sessions are opaque tokens stored as SHA-256 hashes. Organisation roles are the three
-- built-in roles rows; project roles live per project. Personal (pat_) and service (svc_)
-- keys share api_keys with the public write keys.

ALTER TABLE users ADD COLUMN IF NOT EXISTS email_verified_at timestamptz;

CREATE TABLE IF NOT EXISTS sessions (
  id            bytea PRIMARY KEY,               -- sha256 of the cookie token
  user_id       bigint NOT NULL REFERENCES users(id),
  ip            text,
  user_agent    text,
  method        text NOT NULL DEFAULT 'password', -- password | sso | break_glass
  last_seen_at  timestamptz NOT NULL DEFAULT now(),
  expires_at    timestamptz NOT NULL,            -- absolute timeout
  revoked_at    timestamptz,
  created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS sessions_user ON sessions (user_id) WHERE revoked_at IS NULL;

-- one-time links: email verification, password reset, invitations
CREATE TABLE IF NOT EXISTS auth_tokens (
  token_hash      bytea PRIMARY KEY,
  kind            text NOT NULL CHECK (kind IN ('verify','reset','invite')),
  user_id         bigint REFERENCES users(id),
  email           citext,
  organisation_id bigint REFERENCES organisations(id),
  org_role        text,
  project_roles   jsonb NOT NULL DEFAULT '{}',
  invited_by      bigint REFERENCES users(id),
  expires_at      timestamptz NOT NULL,
  used_at         timestamptz,
  created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS login_attempts (
  id     bigserial PRIMARY KEY,
  email  citext,
  ip     text,
  ok     boolean NOT NULL,
  at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS login_attempts_recent ON login_attempts (at);

-- built-in organisation roles
INSERT INTO roles (organisation_id, name, permissions)
SELECT NULL, r.name, r.perms FROM (VALUES
  ('owner',  ARRAY['*']),
  ('admin',  ARRAY['members:write','settings:write','projects:write','keys:write','audit:read']),
  ('member', ARRAY[]::text[])
) AS r(name, perms)
WHERE NOT EXISTS (SELECT 1 FROM roles x WHERE x.organisation_id IS NULL AND x.name = r.name);

-- project roles, and what an organisation member gets by default on a project
CREATE TABLE IF NOT EXISTS project_roles (
  project_id  bigint NOT NULL REFERENCES projects(id),
  user_id     bigint NOT NULL REFERENCES users(id),
  role        text NOT NULL CHECK (role IN ('admin','editor','viewer')),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (project_id, user_id)
);
ALTER TABLE projects ADD COLUMN IF NOT EXISTS default_member_role text NOT NULL DEFAULT 'viewer'
  CHECK (default_member_role IN ('none','viewer','editor'));

-- personal and service keys
ALTER TABLE api_keys DROP CONSTRAINT IF EXISTS api_keys_kind_check;
ALTER TABLE api_keys ADD CONSTRAINT api_keys_kind_check CHECK (kind IN ('write','secret','sentry_dsn','flags_read','personal','service'));
ALTER TABLE api_keys ADD COLUMN IF NOT EXISTS name text;
ALTER TABLE api_keys ADD COLUMN IF NOT EXISTS project_ids bigint[];
ALTER TABLE api_keys ADD COLUMN IF NOT EXISTS expires_at timestamptz;
ALTER TABLE api_keys ADD COLUMN IF NOT EXISTS rotated_from bigint REFERENCES api_keys(id);

-- OIDC single sign-on providers, per organisation (secrets encrypted with SECRET_KEY)
CREATE TABLE IF NOT EXISTS oidc_providers (
  id               bigserial PRIMARY KEY,
  organisation_id  bigint NOT NULL REFERENCES organisations(id),
  name             text NOT NULL,
  issuer           text NOT NULL,
  client_id        text NOT NULL,
  client_secret_enc bytea,
  domains          text[] NOT NULL DEFAULT '{}',
  default_role     text NOT NULL DEFAULT 'member' CHECK (default_role IN ('admin','member')),
  default_project_role text NOT NULL DEFAULT 'viewer' CHECK (default_project_role IN ('none','viewer','editor')),
  role_rules       jsonb NOT NULL DEFAULT '[]',   -- [{ "claim": "groups", "value": "analytics-admins", "role": "admin" }]
  enabled          boolean NOT NULL DEFAULT true,
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE organisations ADD COLUMN IF NOT EXISTS enforce_sso boolean NOT NULL DEFAULT false;

-- who signed in with which provider
CREATE TABLE IF NOT EXISTS user_identities (
  provider_id  bigint NOT NULL REFERENCES oidc_providers(id),
  subject      text NOT NULL,
  user_id      bigint NOT NULL REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (provider_id, subject)
);
