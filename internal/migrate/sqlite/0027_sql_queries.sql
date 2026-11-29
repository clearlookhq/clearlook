-- 0027_sql_queries.sql: saved SQL editor queries (PRD 10)
CREATE TABLE sql_queries (
  id          INTEGER PRIMARY KEY,
  project_id  INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  name        TEXT NOT NULL,
  sql         TEXT NOT NULL,
  created_by  INTEGER REFERENCES users(id) ON DELETE SET NULL,
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL,
  deleted_at  TEXT
);
CREATE INDEX sql_queries_project ON sql_queries(project_id) WHERE deleted_at IS NULL;
