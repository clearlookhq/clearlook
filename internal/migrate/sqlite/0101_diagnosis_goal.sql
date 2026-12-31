-- 0101_diagnosis_goal.sql: what the owner told us about their site, for Diagnosis
CREATE TABLE diagnosis_sites (
  project_id INTEGER PRIMARY KEY,
  kind       TEXT NOT NULL DEFAULT '',    -- portfolio | studio | … ; '' = work it out
  peers      TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(peers)), -- up to 4 sites to lay beside this one
  updated_at TEXT NOT NULL DEFAULT ''
);
