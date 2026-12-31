-- 0108_share_card_photos_and_milestones.sql: the owner's own photo behind a card, and the round
-- numbers a site has passed (Share Cards PRD, SC-10 and the photo look).
CREATE TABLE share_photos (
  id         TEXT PRIMARY KEY,                             -- pho_...
  project_id INTEGER NOT NULL REFERENCES projects(id),
  jpeg       BLOB NOT NULL,                                -- written again by us, so nothing hidden in the file is kept
  lum        REAL NOT NULL,                                -- how bright its brightest parts are, 0 to 1
  created_at TEXT NOT NULL
);
CREATE INDEX share_photos_project ON share_photos (project_id, created_at);

CREATE TABLE share_milestones (
  project_id  INTEGER NOT NULL REFERENCES projects(id),
  metric      TEXT NOT NULL,                               -- visitors, goal:..., revenue, countries, payments, ai
  value       REAL NOT NULL,
  currency    TEXT NOT NULL DEFAULT '',
  found_at    TEXT NOT NULL,
  quiet       INTEGER NOT NULL DEFAULT 0,                  -- passed before we began to watch: kept, never announced
  closed_at   TEXT,                                        -- the owner put it away, or made its card
  PRIMARY KEY (project_id, metric, value)
);

-- the last day each site's totals were looked at, in its own time zone
CREATE TABLE share_milestone_runs (
  project_id  INTEGER PRIMARY KEY REFERENCES projects(id),
  day         TEXT NOT NULL
);

ALTER TABLE share_cards ADD COLUMN made_by_app TEXT;       -- the AI app that made it for its person

-- accounts that came from a card's page: the card and the day, never who
CREATE TABLE share_signups (
  code  TEXT NOT NULL,
  day   TEXT NOT NULL,
  n     INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (code, day)
);
