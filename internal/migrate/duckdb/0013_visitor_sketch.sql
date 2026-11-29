-- 0013_visitor_sketch.sql: HyperLogLog registers per rolled-up day (PRD 40, 39.8). Each row is one
-- register (p = 14: 16384 per sketch, about 0.8% error) holding the highest rank seen. Sketches merge
-- by max(rank) per register across days, so visitors over any range count each person once.
CREATE TABLE visitor_sketch (
  project_id  UBIGINT NOT NULL,
  environment VARCHAR NOT NULL,
  date        DATE NOT NULL,
  dimension   VARCHAR NOT NULL, -- '' for the day's totals
  key         VARCHAR NOT NULL,
  reg         USMALLINT NOT NULL,
  rank        UTINYINT NOT NULL
);
