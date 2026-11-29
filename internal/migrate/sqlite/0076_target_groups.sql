-- 0076_target_groups.sql: target groups (feature flags PRD FX-6, main PRD FF-04, FF-34, FF-36).
-- A named audience flags point at: rules (conditions, JSON as the ruleset carries them) or one
-- of the project's cohorts. Members of a cohort group stay on the server, in memory.
CREATE TABLE target_groups (
  id          TEXT PRIMARY KEY,
  project_id  INTEGER NOT NULL,
  name        TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  kind        TEXT NOT NULL CHECK (kind IN ('rules', 'cohort')),
  conditions  TEXT NOT NULL DEFAULT '[]',
  cohort_id   INTEGER,
  created_by  INTEGER,
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL
);
CREATE INDEX target_groups_project ON target_groups (project_id);
