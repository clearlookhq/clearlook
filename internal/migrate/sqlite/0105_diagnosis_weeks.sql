-- 0105_diagnosis_weeks.sql: searches and links, kept a week at a time, so a change can be seen later
CREATE TABLE diagnosis_weeks (
  project_id INTEGER NOT NULL REFERENCES projects(id),
  week       TEXT NOT NULL,            -- its Monday, 2026-12-07
  kind       TEXT NOT NULL,            -- names | links
  site       TEXT NOT NULL,            -- the site it was read for: a changed site starts again
  body       TEXT NOT NULL,
  PRIMARY KEY (project_id, kind, site, week)
);
