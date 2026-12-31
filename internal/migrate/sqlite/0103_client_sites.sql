-- 0103_client_sites.sql: sites someone looks after for others, each with a report they can send
CREATE TABLE client_sites (
  project_id INTEGER NOT NULL REFERENCES projects(id),
  host       TEXT NOT NULL,
  token      TEXT NOT NULL UNIQUE,         -- 128 random bits: whoever has the link can read it
  added_at   TEXT NOT NULL,
  PRIMARY KEY (project_id, host)
);
-- one row for each check asked for, for the day's allowance; swept after a day
CREATE TABLE client_asks (
  project_id INTEGER NOT NULL,
  at         TEXT NOT NULL
);
CREATE INDEX client_asks_project ON client_asks (project_id, at);
ALTER TABLE diagnosis_sites ADD COLUMN agency TEXT NOT NULL DEFAULT ''; -- the name client reports come from
