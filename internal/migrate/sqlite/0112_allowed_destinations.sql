-- 0112 (SQLite): where a project's links may send people (Deep Links PRD S1). A long link written by
-- anyone (?link=…) is followed only to these hosts, the project's own link domains, the hosts its own
-- links already go to, and the two app stores; anything else gets a page naming where it goes.
CREATE TABLE allowed_destinations (
  project_id   INTEGER NOT NULL REFERENCES projects(id),
  pattern      TEXT NOT NULL,              -- a host, or *.example.com
  verified_by  TEXT NOT NULL DEFAULT 'manual' CHECK (verified_by IN ('dns','store_listing','manual','links')),
  created_at   TEXT NOT NULL,
  PRIMARY KEY (project_id, pattern)
);
