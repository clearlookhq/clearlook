-- 0003_errors.sql (DuckDB): error events (PRD 32.6.4 is the authoritative shape), with project_id
-- because tiny mode keeps one shared table. A burst of identical events is one row with occurrences.
CREATE TABLE error_events (
  id             UUID NOT NULL,
  project_id     UBIGINT NOT NULL,
  environment    VARCHAR NOT NULL DEFAULT 'production',
  timestamp      TIMESTAMP NOT NULL,
  received_at    TIMESTAMP NOT NULL,
  issue_id       VARCHAR NOT NULL,
  fingerprint    VARCHAR NOT NULL DEFAULT '',
  exception_type VARCHAR NOT NULL DEFAULT '',
  message        VARCHAR NOT NULL DEFAULT '',
  frames         VARCHAR NOT NULL DEFAULT '[]',   -- JSON
  level          VARCHAR NOT NULL DEFAULT 'error',
  handled        BOOLEAN,
  release        VARCHAR NOT NULL DEFAULT '',
  platform       VARCHAR NOT NULL DEFAULT '',
  source         VARCHAR NOT NULL DEFAULT 'sentry',
  trace_id       VARCHAR NOT NULL DEFAULT '',
  span_id        VARCHAR NOT NULL DEFAULT '',
  request_id     VARCHAR NOT NULL DEFAULT '',
  session_id     VARCHAR NOT NULL DEFAULT '',
  replay_id      VARCHAR NOT NULL DEFAULT '',
  device_id      VARCHAR NOT NULL DEFAULT '',
  user_id        VARCHAR NOT NULL DEFAULT '',
  properties     JSON,                            -- tags, contexts, request, breadcrumbs, user, sdk
  occurrences    UINTEGER NOT NULL DEFAULT 1
);
