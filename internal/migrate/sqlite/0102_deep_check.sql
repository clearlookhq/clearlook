-- 0102_deep_check.sql: what people say about a finding, and which sites are proven to be someone's
ALTER TABLE diagnosis_sites ADD COLUMN goal TEXT NOT NULL DEFAULT '';        -- the site's job in the owner's own words
ALTER TABLE diagnosis_sites ADD COLUMN claimed TEXT NOT NULL DEFAULT '';     -- the host this project proved is theirs
ALTER TABLE diagnosis_sites ADD COLUMN claimed_at TEXT NOT NULL DEFAULT '';
-- counted by finding and day. Who said it is never kept
CREATE TABLE diagnosis_said (
  day     TEXT NOT NULL,
  finding TEXT NOT NULL,                  -- W13, A6, or 'report' for the whole of it
  said    TEXT NOT NULL,                  -- wrong | intentional | helped
  host    TEXT NOT NULL DEFAULT '',       -- kept for 'wrong' on a public report only, so it can be looked into
  n       INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (day, finding, said, host)
);
