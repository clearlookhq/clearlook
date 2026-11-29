-- 0049_shields.sql: traffic a project leaves out (PRD 9.3 Screen G, 9.9 layer 5, WA-14). Each rule is
-- a list of one kind: IP addresses and CIDR ranges, countries, page paths or hostnames. Matching
-- happens on arrival, where the IP is known; matched hits are not stored or billed, only counted
-- per rule and day so the screen can say what each rule caught.
CREATE TABLE shields (
  id          INTEGER PRIMARY KEY,
  project_id  INTEGER NOT NULL,
  kind        TEXT NOT NULL,       -- ip | country | path | host
  name        TEXT NOT NULL DEFAULT '',
  items       TEXT NOT NULL,       -- one per line
  created_by  INTEGER,
  created_at  TEXT NOT NULL
);
CREATE INDEX shields_project ON shields (project_id);

CREATE TABLE shield_hits (
  shield_id  INTEGER NOT NULL,
  day        TEXT NOT NULL,        -- YYYY-MM-DD, UTC
  hits       INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (shield_id, day)
);
