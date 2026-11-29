-- 0042_script_inventory.sql: what scripts each page group runs, who approved them, and what
-- changed (PRD 31.6.7). Filled from $script_inventory events the browser module sends.
CREATE TABLE script_groups (
  id         INTEGER PRIMARY KEY,
  project_id INTEGER NOT NULL REFERENCES projects(id),
  name       TEXT NOT NULL,
  pattern    TEXT NOT NULL,              -- a path pattern like /checkout/*
  payment    INTEGER NOT NULL DEFAULT 0, -- "This is a payment page": changes page someone
  position   INTEGER NOT NULL DEFAULT 0,
  UNIQUE (project_id, name)
);

CREATE TABLE scripts (
  id            INTEGER PRIMARY KEY,
  project_id    INTEGER NOT NULL REFERENCES projects(id),
  group_name    TEXT NOT NULL,           -- "All pages" when no group matches
  kind          TEXT NOT NULL,           -- script | inline | frame | connect
  url           TEXT NOT NULL,           -- origin + path (no query); the hash for inline; the origin for connect
  origin        TEXT NOT NULL,
  integrity     INTEGER NOT NULL DEFAULT 0, -- the page asks the browser to check it (SRI)
  sha256        TEXT,                    -- inline: from the browser; scripts: fetched by the server
  fetched_at    TEXT,
  first_seen    TEXT NOT NULL,
  last_seen     TEXT NOT NULL,
  pages         TEXT NOT NULL DEFAULT '[]', -- a few paths it was seen on
  approved      INTEGER NOT NULL DEFAULT 0,
  justification TEXT,
  approved_by   INTEGER,
  approved_at   TEXT,
  approved_hash TEXT,                    -- the hash that was approved
  UNIQUE (project_id, group_name, kind, url)
);

CREATE TABLE script_origins (
  project_id INTEGER NOT NULL REFERENCES projects(id),
  origin     TEXT NOT NULL,
  versioned  INTEGER NOT NULL DEFAULT 0, -- "versioned and changes often": alert on origin change only
  PRIMARY KEY (project_id, origin)
);

CREATE TABLE script_alerts (
  id          INTEGER PRIMARY KEY,
  project_id  INTEGER NOT NULL REFERENCES projects(id),
  group_name  TEXT NOT NULL,
  payment     INTEGER NOT NULL DEFAULT 0,
  kind        TEXT NOT NULL,             -- new_origin | hash_changed | http_script | new_connect
  script_id   INTEGER,
  detail      TEXT NOT NULL,
  created_at  TEXT NOT NULL,
  resolved_at TEXT,
  resolved_by INTEGER,
  resolution  TEXT
);
CREATE INDEX script_alerts_open ON script_alerts (project_id, resolved_at);

-- how far the processor has read the event store, by ingestion time
CREATE TABLE script_inventory_state (
  id         INTEGER PRIMARY KEY CHECK (id = 1),
  watermark  TEXT NOT NULL
);
