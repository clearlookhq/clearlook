-- 0005_errors.sql (SQLite): error tracking (PRD 14.5, 14.7). Issue rows and the hash → issue map
-- live here; error events live in the event store. An issue's state is kept per environment, so
-- resolving it in staging does not resolve it in production.
CREATE TABLE issues (
  id            TEXT PRIMARY KEY,               -- iss_
  project_id    INTEGER NOT NULL REFERENCES projects(id),
  short_id      INTEGER NOT NULL,               -- 1, 2, 3 per project, for people to say "issue 42"
  title         TEXT NOT NULL,                  -- type and message
  type          TEXT NOT NULL,
  message       TEXT NOT NULL,
  culprit       TEXT NOT NULL DEFAULT '',       -- top in-app frame
  level         TEXT NOT NULL DEFAULT 'error',
  platform      TEXT NOT NULL DEFAULT '',
  first_seen    TEXT NOT NULL,
  last_seen     TEXT NOT NULL,
  first_release TEXT NOT NULL DEFAULT '',
  last_release  TEXT NOT NULL DEFAULT '',
  merged_into   TEXT,
  algo_version  INTEGER NOT NULL DEFAULT 1,
  UNIQUE (project_id, short_id)
);
CREATE INDEX issues_project ON issues(project_id, last_seen);

CREATE TABLE issue_hashes (
  project_id    INTEGER NOT NULL,
  hash          TEXT NOT NULL,                  -- 32 hex characters
  issue_id      TEXT NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
  kind          TEXT NOT NULL,                  -- custom | in_app | system | message
  algo_version  INTEGER NOT NULL DEFAULT 1,
  created_at    TEXT NOT NULL,
  PRIMARY KEY (project_id, hash)
);

-- state per issue and environment (14.7)
CREATE TABLE issue_states (
  issue_id         TEXT NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
  environment      TEXT NOT NULL,
  status           TEXT NOT NULL DEFAULT 'unresolved' CHECK (status IN ('unresolved','resolved','muted')),
  substatus        TEXT NOT NULL DEFAULT 'new' CHECK (substatus IN ('new','ongoing','regressed','escalating','')),
  resolution       TEXT CHECK (resolution IN ('now','in_next_release','in_release')),
  resolved_release TEXT,                        -- in_release X, or the release that came next
  resolved_at      TEXT,
  resolved_by      INTEGER,
  mute_until       TEXT,
  first_seen       TEXT NOT NULL,
  last_seen        TEXT NOT NULL,
  events           INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (issue_id, environment)
);
CREATE INDEX issue_states_list ON issue_states(environment, status, last_seen);

CREATE TABLE issue_history (
  id          TEXT PRIMARY KEY,
  issue_id    TEXT NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
  environment TEXT NOT NULL,
  at          TEXT NOT NULL,
  kind        TEXT NOT NULL,                    -- first_seen, regressed, resolved, unresolved, muted, unmuted
  actor       TEXT,
  detail_json TEXT
);
CREATE INDEX issue_history_issue ON issue_history(issue_id, at);

CREATE TABLE releases (
  project_id   INTEGER NOT NULL,
  version      TEXT NOT NULL,
  first_seen   TEXT NOT NULL,
  seq          INTEGER NOT NULL,                -- first-seen order, the fallback when versions are not semver
  PRIMARY KEY (project_id, version)
);

-- item types we skip, counted so a person can see "transactions arrive but are ignored" (14.2)
CREATE TABLE ingest_counters (
  project_id   INTEGER NOT NULL,
  kind         TEXT NOT NULL,
  day          TEXT NOT NULL,
  n            INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (project_id, kind, day)
);

-- DSN keys are public by design (they ship in browser code), so the key itself is kept to show the
-- DSN again; api_keys holds its hash for checking, like every other key.
CREATE TABLE dsn_keys (
  project_id   INTEGER NOT NULL REFERENCES projects(id),
  public_key   TEXT NOT NULL UNIQUE,
  created_at   TEXT NOT NULL,
  revoked_at   TEXT
);
