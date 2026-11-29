-- 0041_exports.sql: "Store a copy in your own space" (PRD 39). A destination is a place the team
-- owns (a bucket, an AWS role, a Google Drive folder); the engine copies raw data to it every
-- 6 hours as Parquet, a manifest written last. Secrets are only ever stored sealed.
CREATE TABLE export_destinations (
  id                INTEGER PRIMARY KEY,
  project_id        INTEGER NOT NULL REFERENCES projects(id),
  kind              TEXT NOT NULL,            -- s3_key | s3_role | gdrive
  provider          TEXT NOT NULL,            -- r2 | b2 | s3 | aws | gdrive
  name              TEXT NOT NULL,
  config            TEXT NOT NULL DEFAULT '{}', -- endpoint, bucket, region, prefix, role ARNs, external id, folder id: none secret
  secret_ciphertext BLOB,                     -- envelope-sealed key secret or refresh token
  secret_last4      TEXT,
  status            TEXT NOT NULL DEFAULT 'active', -- active | paused
  pause_class       TEXT,                     -- auth_revoked | not_found | quota_full | admin_blocked | transient | user
  last_error        TEXT,
  failing_since     TEXT,                     -- first of the current run of transient failures
  told_24h          INTEGER NOT NULL DEFAULT 0,
  frequency_hours   INTEGER NOT NULL DEFAULT 6,
  start_at          TEXT NOT NULL,            -- the first window: everything still held at full detail
  watermark         TEXT,                     -- end of the newest window copied for every data kind
  last_success_at   TEXT,
  bytes_held        INTEGER NOT NULL DEFAULT 0,
  read_order        INTEGER NOT NULL DEFAULT 0,
  created_by        INTEGER,
  created_at        TEXT NOT NULL
);
CREATE INDEX export_destinations_project ON export_destinations (project_id);

CREATE TABLE export_runs (
  id             TEXT PRIMARY KEY,            -- UUIDv7
  destination_id INTEGER NOT NULL REFERENCES export_destinations(id) ON DELETE CASCADE,
  project_id     INTEGER NOT NULL,
  data_kind      TEXT NOT NULL,               -- events | error_events
  window_start   TEXT NOT NULL,
  window_end     TEXT NOT NULL,
  status         TEXT NOT NULL,               -- pending | uploading | committed | failed | paused
  attempt        INTEGER NOT NULL DEFAULT 0,
  files          INTEGER NOT NULL DEFAULT 0,
  rows           INTEGER NOT NULL DEFAULT 0,
  bytes          INTEGER NOT NULL DEFAULT 0,
  backfill       INTEGER NOT NULL DEFAULT 0,
  started_at     TEXT,
  finished_at    TEXT,
  heartbeat_at   TEXT,
  next_try_at    TEXT,
  error_class    TEXT,
  error          TEXT,
  UNIQUE (destination_id, data_kind, window_start)
);
CREATE INDEX export_runs_destination ON export_runs (destination_id, window_start);

-- the file index (39.7.1): what each committed run wrote, for read-back and Drive overwrites
CREATE TABLE export_files (
  run_id         TEXT NOT NULL REFERENCES export_runs(id) ON DELETE CASCADE,
  destination_id INTEGER NOT NULL,
  key            TEXT NOT NULL,
  remote_id      TEXT,                        -- Drive file id
  rows           INTEGER NOT NULL,
  bytes          INTEGER NOT NULL,
  sha256         TEXT NOT NULL,
  min_ts         TEXT,
  max_ts         TEXT,
  schema_version TEXT NOT NULL,
  PRIMARY KEY (destination_id, key)
);
