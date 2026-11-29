-- 0012_cohorts.sql (DuckDB): who is in each cohort (PRD 10.8). The definition lives in meta.db;
-- this is the answer, replaced whole when a dynamic cohort is recalculated. person is the same key
-- insights count people by: the merged user id, or the device id of someone never identified.
CREATE TABLE cohort_members (
  project_id UBIGINT NOT NULL,
  cohort_id  BIGINT  NOT NULL,
  person     VARCHAR NOT NULL,
  added_at   TIMESTAMP NOT NULL DEFAULT now()
);
