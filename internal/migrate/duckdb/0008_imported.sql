-- 0008_imported.sql: history imported from another tool (PRD 9.13), as daily totals per dimension.
-- Never mixed into events; each row belongs to one import, so deleting the import drops exactly it.
-- dimension '' with key '' holds the day's totals.
CREATE TABLE imported_daily (
  project_id  UBIGINT NOT NULL,
  environment VARCHAR NOT NULL,
  import_id   VARCHAR NOT NULL,
  date        DATE NOT NULL,
  dimension   VARCHAR NOT NULL,
  key         VARCHAR NOT NULL,
  visitors    BIGINT NOT NULL DEFAULT 0,
  visits      BIGINT NOT NULL DEFAULT 0,
  pageviews   BIGINT NOT NULL DEFAULT 0,
  bounces     BIGINT NOT NULL DEFAULT 0,
  duration    BIGINT NOT NULL DEFAULT 0,   -- total seconds across the day's visits
  events      BIGINT NOT NULL DEFAULT 0
);
