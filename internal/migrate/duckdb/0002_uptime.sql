-- 0002_uptime.sql (DuckDB): raw uptime checks, the same columns as ClickHouse uptime_checks (PRD 26.10).
CREATE TABLE uptime_checks (
  project_id     UBIGINT NOT NULL,
  monitor_id     VARCHAR NOT NULL,
  probe_id       VARCHAR NOT NULL,
  ts             TIMESTAMP NOT NULL,
  ok             BOOLEAN NOT NULL,
  status         VARCHAR NOT NULL,            -- up | degraded | fail
  cause          VARCHAR NOT NULL DEFAULT '',
  http_status    USMALLINT NOT NULL DEFAULT 0,
  dns_ms         UINTEGER, connect_ms UINTEGER, tls_ms UINTEGER, ttfb_ms UINTEGER,
  total_ms       UINTEGER NOT NULL DEFAULT 0,
  resolved_ip    VARCHAR NOT NULL DEFAULT '',
  error          VARCHAR NOT NULL DEFAULT '',
  body_excerpt   VARCHAR NOT NULL DEFAULT '', -- only on failure, at most 2 KB
  heartbeat_kind VARCHAR NOT NULL DEFAULT ''
);
