-- 0025_event_definitions.sql: what an event means, in the team's own words (Data page)
CREATE TABLE event_definitions (
  project_id  INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  event       TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  updated_by  INTEGER REFERENCES users(id) ON DELETE SET NULL,
  updated_at  TEXT NOT NULL,
  PRIMARY KEY (project_id, event)
);
