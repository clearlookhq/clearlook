-- 0017_logs_spans.sql: server logs and trace spans (go-to-market PRD 7.2, M-7), from Vercel drains or
-- any OpenTelemetry SDK. Kept 14 days. The client's IP address is never stored.
CREATE TABLE IF NOT EXISTS logs (
  project_id    UBIGINT NOT NULL,
  ts            TIMESTAMP NOT NULL,
  level         VARCHAR NOT NULL DEFAULT 'info',
  source        VARCHAR NOT NULL DEFAULT '',
  message       VARCHAR NOT NULL DEFAULT '',
  method        VARCHAR NOT NULL DEFAULT '',
  path          VARCHAR NOT NULL DEFAULT '',
  status        INTEGER,
  host          VARCHAR NOT NULL DEFAULT '',
  request_id    VARCHAR NOT NULL DEFAULT '',
  trace_id      VARCHAR NOT NULL DEFAULT '',
  span_id       VARCHAR NOT NULL DEFAULT '',
  deployment_id VARCHAR NOT NULL DEFAULT '',
  environment   VARCHAR NOT NULL DEFAULT '',
  service       VARCHAR NOT NULL DEFAULT '',
  provider      VARCHAR NOT NULL DEFAULT '',
  attrs         VARCHAR NOT NULL DEFAULT '{}'
);
CREATE TABLE IF NOT EXISTS spans (
  project_id  UBIGINT NOT NULL,
  trace_id    VARCHAR NOT NULL,
  span_id     VARCHAR NOT NULL,
  parent_id   VARCHAR NOT NULL DEFAULT '',
  name        VARCHAR NOT NULL DEFAULT '',
  kind        VARCHAR NOT NULL DEFAULT '',
  ts          TIMESTAMP NOT NULL,
  duration_ms DOUBLE NOT NULL DEFAULT 0,
  ok          BOOLEAN NOT NULL DEFAULT true,
  status      INTEGER,
  path        VARCHAR NOT NULL DEFAULT '',
  service     VARCHAR NOT NULL DEFAULT '',
  attrs       VARCHAR NOT NULL DEFAULT '{}'
);
