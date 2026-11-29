-- v0.1 application tables (PRD section 7.3). Every table has created_at and updated_at.
CREATE EXTENSION IF NOT EXISTS citext;

CREATE TABLE IF NOT EXISTS organisations (
  id            bigserial PRIMARY KEY,
  name          text NOT NULL,
  slug          text UNIQUE NOT NULL,
  data_region   text NOT NULL DEFAULT 'self-hosted',
  settings      jsonb NOT NULL DEFAULT '{}',
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS projects (
  id              bigserial PRIMARY KEY,
  organisation_id bigint NOT NULL REFERENCES organisations(id),
  name            text NOT NULL,
  timezone        text NOT NULL DEFAULT 'UTC',
  tracking_mode_default text NOT NULL DEFAULT 'consent_free'
                  CHECK (tracking_mode_default IN ('consent_free','identified')),
  store_ip        boolean NOT NULL DEFAULT false,
  transfer_basis  text,
  settings        jsonb NOT NULL DEFAULT '{}',
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS environments (
  id          bigserial PRIMARY KEY,
  project_id  bigint NOT NULL REFERENCES projects(id),
  name        text NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (project_id, name)
);

CREATE TABLE IF NOT EXISTS users (
  id                bigserial PRIMARY KEY,
  email             citext UNIQUE NOT NULL,
  name              text,
  password_hash     text,
  mfa_secret_enc    bytea,
  is_instance_admin boolean NOT NULL DEFAULT false,
  last_login_at     timestamptz,
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS roles (
  id              bigserial PRIMARY KEY,
  organisation_id bigint REFERENCES organisations(id),
  name            text NOT NULL,
  permissions     text[] NOT NULL,
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS memberships (
  user_id         bigint NOT NULL REFERENCES users(id),
  organisation_id bigint NOT NULL REFERENCES organisations(id),
  role_id         bigint NOT NULL REFERENCES roles(id),
  project_ids     bigint[],
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, organisation_id)
);

CREATE TABLE IF NOT EXISTS api_keys (
  id              bigserial PRIMARY KEY,
  project_id      bigint REFERENCES projects(id),
  organisation_id bigint REFERENCES organisations(id),
  kind            text NOT NULL CHECK (kind IN ('write','secret','sentry_dsn','flags_read')),
  prefix          text NOT NULL,
  key_hash        bytea NOT NULL UNIQUE,
  scopes          text[] NOT NULL DEFAULT '{}',
  allowed_origins text[],
  created_by      bigint REFERENCES users(id),
  last_used_at    timestamptz,
  revoked_at      timestamptz,
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS dashboards (
  id          bigserial PRIMARY KEY,
  project_id  bigint NOT NULL REFERENCES projects(id),
  name        text NOT NULL,
  layout      jsonb NOT NULL DEFAULT '[]',
  filters     jsonb NOT NULL DEFAULT '{}',
  timezone    text,
  share_token text UNIQUE,
  created_by  bigint REFERENCES users(id),
  deleted_at  timestamptz,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS insights (
  id            bigserial PRIMARY KEY,
  project_id    bigint NOT NULL REFERENCES projects(id),
  name          text NOT NULL,
  query_spec    jsonb NOT NULL,
  spec_version  int NOT NULL,
  timezone      text,
  dashboard_ids bigint[] NOT NULL DEFAULT '{}',
  created_by    bigint REFERENCES users(id),
  deleted_at    timestamptz,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now()
);

-- goals for web analytics (Screen C): evaluated at query time
CREATE TABLE IF NOT EXISTS goals (
  id          bigserial PRIMARY KEY,
  project_id  bigint NOT NULL REFERENCES projects(id),
  name        text NOT NULL,
  kind        text NOT NULL CHECK (kind IN ('pageview','event')),
  match       jsonb NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now()
);

-- identity source of truth (section 7.4); mirrored to ClickHouse
CREATE TABLE IF NOT EXISTS device_user_links (
  project_id  bigint NOT NULL,
  environment text NOT NULL,
  device_id   text NOT NULL,
  user_id     text NOT NULL,
  linked_at   timestamptz NOT NULL,
  source      text NOT NULL DEFAULT 'identify',
  version     bigint NOT NULL DEFAULT 1,
  is_deleted  boolean NOT NULL DEFAULT false,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (project_id, environment, device_id, user_id)
);
