-- 0004_status.sql (SQLite): public status pages (PRD 27.11). Rendered files live on disk and in
-- memory, never read from here on the public request path (27.8).
CREATE TABLE status_pages (
  id               TEXT PRIMARY KEY,               -- sp_ + 16 chars
  project_id       INTEGER NOT NULL REFERENCES projects(id),
  slug             TEXT NOT NULL UNIQUE,           -- default address /status/{slug}
  name             TEXT NOT NULL,
  visibility       TEXT NOT NULL DEFAULT 'public' CHECK (visibility IN ('public','password')),
  password_hash    TEXT,
  theme            TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(theme)),  -- colour, mode, logo_url, website, footer
  custom_css       TEXT,
  show_powered_by  INTEGER NOT NULL DEFAULT 1,
  auto_post_mode   TEXT NOT NULL DEFAULT 'draft' CHECK (auto_post_mode IN ('colour_only','draft','publish')),
  partial_weight   REAL NOT NULL DEFAULT 0.5,
  published_at     TEXT,
  created_at       TEXT NOT NULL,
  updated_at       TEXT NOT NULL
);

CREATE TABLE status_page_domains (
  hostname         TEXT PRIMARY KEY,
  page_id          TEXT NOT NULL REFERENCES status_pages(id) ON DELETE CASCADE,
  state            TEXT NOT NULL CHECK (state IN ('pending','verified','active','failed','disabled')),
  verify_method    TEXT NOT NULL CHECK (verify_method IN ('cname','txt')),
  verify_token     TEXT NOT NULL,
  last_checked_at  TEXT,
  error            TEXT,
  created_at       TEXT NOT NULL
);

CREATE TABLE status_components (
  id               TEXT PRIMARY KEY,               -- cmp_
  page_id          TEXT NOT NULL REFERENCES status_pages(id) ON DELETE CASCADE,
  group_name       TEXT,
  name             TEXT NOT NULL,
  description      TEXT,
  position         INTEGER NOT NULL,
  rule             TEXT NOT NULL DEFAULT 'any_down' CHECK (rule IN ('any_down','all_down','majority')),
  manual_status    TEXT CHECK (manual_status IN ('operational','degraded','partial_outage','major_outage','maintenance')),
  manual_until     TEXT,
  show_uptime      INTEGER NOT NULL DEFAULT 1,
  created_at       TEXT NOT NULL
);

CREATE TABLE status_component_monitors (
  component_id     TEXT NOT NULL REFERENCES status_components(id) ON DELETE CASCADE,
  monitor_id       TEXT NOT NULL REFERENCES monitors(id) ON DELETE CASCADE,
  PRIMARY KEY (component_id, monitor_id)
);

-- every change of a component's public status, for the bars and the uptime figure (27.5)
CREATE TABLE status_component_history (
  component_id     TEXT NOT NULL REFERENCES status_components(id) ON DELETE CASCADE,
  started_at       TEXT NOT NULL,
  status           TEXT NOT NULL,
  source           TEXT NOT NULL,                  -- monitors | manual
  PRIMARY KEY (component_id, started_at)
);

-- public incident posts (section 28 owns full incidents; v0.1 keeps the public part here)
CREATE TABLE status_incidents (
  id               TEXT PRIMARY KEY,               -- inc_
  page_id          TEXT NOT NULL REFERENCES status_pages(id) ON DELETE CASCADE,
  title            TEXT NOT NULL,
  impact           TEXT NOT NULL DEFAULT 'minor' CHECK (impact IN ('none','minor','major','critical','maintenance')),
  state            TEXT NOT NULL CHECK (state IN ('draft','investigating','identified','monitoring','resolved','scheduled','in_progress','completed')),
  components       TEXT NOT NULL DEFAULT '[]',     -- component ids
  auto_from        TEXT,                           -- the alert that made a draft
  starts_at        TEXT,                           -- maintenance
  ends_at          TEXT,
  created_at       TEXT NOT NULL,
  resolved_at      TEXT
);
CREATE INDEX status_incidents_page ON status_incidents(page_id, created_at);

CREATE TABLE status_incident_updates (
  id               TEXT PRIMARY KEY,
  incident_id      TEXT NOT NULL REFERENCES status_incidents(id) ON DELETE CASCADE,
  state            TEXT NOT NULL,
  body             TEXT NOT NULL,
  notify           INTEGER NOT NULL DEFAULT 1,
  at               TEXT NOT NULL
);

CREATE TABLE status_subscribers (
  id               TEXT PRIMARY KEY,
  page_id          TEXT NOT NULL REFERENCES status_pages(id) ON DELETE CASCADE,
  kind             TEXT NOT NULL CHECK (kind IN ('email','webhook','slack')),
  address          TEXT NOT NULL,
  component_ids    TEXT,                           -- NULL = everything
  token_hash       BLOB NOT NULL,                  -- confirm and unsubscribe links
  confirmed_at     TEXT,
  disabled_at      TEXT,
  bounces          INTEGER NOT NULL DEFAULT 0,
  created_at       TEXT NOT NULL,
  UNIQUE (page_id, kind, address)
);
