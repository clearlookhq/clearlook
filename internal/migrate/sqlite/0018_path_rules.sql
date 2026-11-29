-- 0018_path_rules.sql: path cleaning (PRD 9.10, WA-19): a path that matches a pattern is shown as
-- its alias everywhere (cards, filters, goals), at query time, so the rules cover past data too
CREATE TABLE web_path_rules (
  project_id INTEGER NOT NULL REFERENCES projects(id),
  position   INTEGER NOT NULL,
  pattern    TEXT NOT NULL,   -- a regular expression matched against the whole path
  alias      TEXT NOT NULL,
  PRIMARY KEY (project_id, position)
);
