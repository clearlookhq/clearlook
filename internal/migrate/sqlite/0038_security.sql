-- 0038_security.sql: "Am I safe?" passive checks per project (PRD 31, SEC-02/03/07)
CREATE TABLE security_checks (
  id         INTEGER PRIMARY KEY,
  project_id INTEGER NOT NULL REFERENCES projects(id),
  url        TEXT NOT NULL,
  ran_at     TEXT NOT NULL,
  score      INTEGER NOT NULL,
  grade      TEXT NOT NULL,
  report     TEXT NOT NULL CHECK (json_valid(report))
);
CREATE INDEX security_checks_project ON security_checks (project_id, ran_at);
