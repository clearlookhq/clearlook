-- 0008_links.sql (SQLite): short links (PRD 30). Clicks are $link_click events in the event store.
CREATE TABLE link_domains (
  hostname         TEXT PRIMARY KEY,               -- lower-case
  project_id       INTEGER NOT NULL REFERENCES projects(id),
  state            TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','live','failed','disabled')),
  verify_method    TEXT NOT NULL CHECK (verify_method IN ('cname','txt')),
  verify_token     TEXT NOT NULL,
  last_checked_at  TEXT,
  error            TEXT,
  created_at       TEXT NOT NULL
);

CREATE TABLE links (
  id               TEXT PRIMARY KEY,               -- lnk_
  project_id       INTEGER NOT NULL REFERENCES projects(id),
  domain           TEXT NOT NULL DEFAULT '',       -- '' = the instance's own host under /l/
  slug             TEXT NOT NULL,                  -- lower-case
  destination      TEXT NOT NULL,
  title            TEXT NOT NULL DEFAULT '',
  tags             TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(tags)),
  campaign         TEXT NOT NULL DEFAULT '',
  utm              TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(utm)),
  redirect_type    INTEGER NOT NULL DEFAULT 302 CHECK (redirect_type IN (301,302,307)),
  passthrough      TEXT NOT NULL DEFAULT '[]',
  status           TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','paused','flagged','scan_pending')),
  flag_reason      TEXT,
  qr_style         TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(qr_style)),
  created_by       INTEGER,
  created_at       TEXT NOT NULL,
  updated_at       TEXT NOT NULL,
  scanned_at       TEXT,
  deleted_at       TEXT
);
CREATE UNIQUE INDEX links_slug ON links(domain, slug) WHERE deleted_at IS NULL;
CREATE INDEX links_project ON links(project_id, created_at);

-- a deleted slug waits 30 days before reuse, so printed links never jump to a new target (30.5)
CREATE TABLE slug_holds (
  domain     TEXT NOT NULL,
  slug       TEXT NOT NULL,
  until      TEXT NOT NULL,
  PRIMARY KEY (domain, slug)
);

CREATE TABLE abuse_reports (
  id          TEXT PRIMARY KEY,
  link_id     TEXT REFERENCES links(id) ON DELETE CASCADE,
  short_url   TEXT NOT NULL,
  reason      TEXT NOT NULL CHECK (reason IN ('phishing','malware','spam','illegal','other')),
  email       TEXT,
  visitor     TEXT NOT NULL,                       -- daily visitor hash, never an IP
  created_at  TEXT NOT NULL
);
