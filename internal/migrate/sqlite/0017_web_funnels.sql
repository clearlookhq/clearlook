-- 0017_web_funnels.sql: funnels on the web analytics page (PRD 9.11, WA-22): 2 to 10 goals in
-- order, counted within one visit
CREATE TABLE web_funnels (
  id          TEXT PRIMARY KEY,                -- fun_...
  project_id  INTEGER NOT NULL REFERENCES projects(id),
  name        TEXT NOT NULL,
  goal_ids    TEXT NOT NULL CHECK (json_valid(goal_ids)),
  created_by  INTEGER REFERENCES users(id),
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  deleted_at  TEXT
);
