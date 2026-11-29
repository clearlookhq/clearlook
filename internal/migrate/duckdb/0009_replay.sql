-- Session replay (PRD 11.6): chunks live on disk, zstd, one folder per session; only what search
-- and the list need lives here, one row per chunk. Sessions are aggregated at query time.
CREATE TABLE replay_chunks (
  project_id     UBIGINT   NOT NULL,
  session_id     VARCHAR   NOT NULL,
  window_id      VARCHAR   NOT NULL,
  seq            INTEGER   NOT NULL,
  file           VARCHAR   NOT NULL,
  first_ts       TIMESTAMP NOT NULL,
  last_ts        TIMESTAMP NOT NULL,
  received_at    TIMESTAMP NOT NULL,
  bytes          BIGINT    NOT NULL,
  raw_bytes      BIGINT    NOT NULL,
  events         INTEGER   NOT NULL,
  clicks         INTEGER   NOT NULL DEFAULT 0,
  keypresses     INTEGER   NOT NULL DEFAULT 0,
  console_errors INTEGER   NOT NULL DEFAULT 0,
  console_warns  INTEGER   NOT NULL DEFAULT 0,
  rage_clicks    INTEGER   NOT NULL DEFAULT 0,
  dead_clicks    INTEGER   NOT NULL DEFAULT 0,
  active_ms      BIGINT    NOT NULL DEFAULT 0,
  full_snapshot  BOOLEAN   NOT NULL DEFAULT false,
  first_url      VARCHAR   NOT NULL DEFAULT '',
  urls           VARCHAR[] NOT NULL DEFAULT [],
  stop_reason    VARCHAR   NOT NULL DEFAULT '',
  PRIMARY KEY (project_id, session_id, window_id, seq)
);
