-- 0091_mobile.sql: Clearlook for mobile apps (mobile PRD, M1).
--   mobile_apps          the apps a project's key may send from: platform + package name / bundle id.
--                        The first app to send registers itself (pending until the owner confirms);
--                        after that, any other id is refused.
--   mobile_event_ids     each event's id for 7 days, so a resent batch is never counted twice
--   mobile_symbols       ProGuard/R8 mapping files (and later dSYMs, Flutter symbols), per app build
--   mobile_upload_tokens the secret, symbols-only token build steps use; never the public key
CREATE TABLE mobile_apps (
  id          INTEGER PRIMARY KEY,
  project_id  INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  platform    TEXT NOT NULL CHECK (platform IN ('android','ios')),
  bundle_id   TEXT NOT NULL,
  name        TEXT NOT NULL DEFAULT '',
  status      TEXT NOT NULL DEFAULT 'confirmed' CHECK (status IN ('pending','confirmed')),
  first_seen  TEXT,
  last_seen   TEXT,
  created_at  TEXT NOT NULL,
  UNIQUE (project_id, platform, bundle_id)
);
CREATE TABLE mobile_event_ids (
  id   TEXT PRIMARY KEY,
  day  TEXT NOT NULL
) WITHOUT ROWID;
CREATE INDEX mobile_event_ids_day ON mobile_event_ids (day);
CREATE TABLE mobile_symbols (
  id          TEXT PRIMARY KEY,
  project_id  INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  app_id      INTEGER REFERENCES mobile_apps(id) ON DELETE CASCADE,
  kind        TEXT NOT NULL CHECK (kind IN ('proguard','dsym','flutter','sourcemap')),
  version     TEXT NOT NULL,
  build       TEXT NOT NULL DEFAULT '',
  sha256      TEXT NOT NULL,
  size        INTEGER NOT NULL,
  created_at  TEXT NOT NULL,
  last_used_at TEXT
);
CREATE INDEX mobile_symbols_find ON mobile_symbols (project_id, kind, version, build);
CREATE TABLE mobile_upload_tokens (
  project_id  INTEGER PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
  token_hash  BLOB NOT NULL,
  hint        TEXT NOT NULL,
  created_at  TEXT NOT NULL
);
