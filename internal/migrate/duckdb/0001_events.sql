-- 0001_events.sql (DuckDB, tiny mode). Same columns as the ClickHouse events table (PRD 7.2), so
-- `migrate --to=scale` streams rows across unchanged. One shared table; every plan carries a
-- project_id predicate (change log row 4). Compaction will keep it sorted by
-- (project_id, day, event, device hash, timestamp) (change log row 5).
CREATE TABLE events (
  id               UUID NOT NULL,
  project_id       UBIGINT NOT NULL,
  environment      VARCHAR NOT NULL DEFAULT 'production',
  event            VARCHAR NOT NULL,
  timestamp        TIMESTAMP NOT NULL,        -- UTC
  client_timestamp TIMESTAMP,
  received_at      TIMESTAMP,
  ts_status        VARCHAR,
  device_id        VARCHAR NOT NULL,
  user_id          VARCHAR NOT NULL DEFAULT '',
  session_id       VARCHAR NOT NULL DEFAULT '',
  tracking_mode    VARCHAR,
  account_ids      JSON,
  properties       JSON,
  country_code     VARCHAR NOT NULL DEFAULT '',
  region_code      VARCHAR NOT NULL DEFAULT '',
  city             VARCHAR NOT NULL DEFAULT '',
  browser          VARCHAR NOT NULL DEFAULT '',
  browser_version  VARCHAR NOT NULL DEFAULT '',
  os               VARCHAR NOT NULL DEFAULT '',
  os_version       VARCHAR NOT NULL DEFAULT '',
  device_type      VARCHAR NOT NULL DEFAULT '',
  referrer_domain  VARCHAR NOT NULL DEFAULT '',
  channel          VARCHAR NOT NULL DEFAULT '',
  utm_source       VARCHAR NOT NULL DEFAULT '',
  utm_medium       VARCHAR NOT NULL DEFAULT '',
  utm_campaign     VARCHAR NOT NULL DEFAULT '',
  is_bot           BOOLEAN NOT NULL DEFAULT false,
  lib              VARCHAR NOT NULL DEFAULT '',
  lib_version      VARCHAR NOT NULL DEFAULT '',
  ip               VARCHAR,                  -- NULL unless the project stores IPs
  batch_id         UUID,
  pathname         VARCHAR NOT NULL DEFAULT '', -- ClickHouse materialises these two; here capture writes them
  host             VARCHAR NOT NULL DEFAULT ''
);

-- a batch stored once, however often it is retried or replayed (Append idempotency, PRD 32.5)
CREATE TABLE ingested_batches (
  batch_id    VARCHAR PRIMARY KEY,
  project_id  UBIGINT NOT NULL,
  rows        INTEGER NOT NULL,
  ingested_at TIMESTAMP NOT NULL DEFAULT now()
);
