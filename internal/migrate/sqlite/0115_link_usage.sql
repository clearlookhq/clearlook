-- 0115 (SQLite): taps on each project's links, by month (Deep Links PRD, hosted fair use). Links
-- never stop working over the limit; the owner is told once a month and offered self-hosting.
CREATE TABLE link_usage (
  project_id INTEGER NOT NULL REFERENCES projects(id),
  month      TEXT NOT NULL,              -- 2026-12
  taps       INTEGER NOT NULL DEFAULT 0,
  told_at    TEXT,                       -- when the owner was emailed about going over
  PRIMARY KEY (project_id, month)
);
