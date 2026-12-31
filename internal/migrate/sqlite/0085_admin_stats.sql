-- 0085_admin_stats.sql: what /admin reads (admin spec AD-2). Small, pre-computed rows, so admin
-- pages never scan raw data on load. Totals only: never a visitor, a page or a customer's data.
CREATE TABLE admin_daily (
  date      TEXT NOT NULL,             -- YYYY-MM-DD, UTC
  metric    TEXT NOT NULL,
  dimension TEXT NOT NULL DEFAULT '',  -- '' for the total, else a split (sign-in method, setup path…)
  value     REAL NOT NULL,
  PRIMARY KEY (date, metric, dimension)
);
-- the server's own health, one sample a minute, kept 7 days
CREATE TABLE admin_minute (
  time   TEXT NOT NULL,                -- the minute, RFC 3339, UTC
  metric TEXT NOT NULL,
  value  REAL NOT NULL,
  PRIMARY KEY (time, metric)
);
