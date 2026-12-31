-- 0104_jev_use.sql: how much the decision model read each month, for the monthly cap
CREATE TABLE jev_use (
  month  TEXT PRIMARY KEY,           -- 2026-12
  tokens INTEGER NOT NULL DEFAULT 0
);
