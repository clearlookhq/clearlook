-- 0010_insights.sql: saved insights, dashboards and scheduled reports (PRD 10.11), the SQLite
-- side of Postgres 0001/0003/0004. The question is kept as the page's own settings (query_spec),
-- never SQL; a dashboard keeps its tiles as one ordered JSON list in layout.
CREATE TABLE insights (
  id            INTEGER PRIMARY KEY,
  project_id    INTEGER NOT NULL REFERENCES projects(id),
  name          TEXT NOT NULL,
  kind          TEXT NOT NULL DEFAULT 'trends',
  description   TEXT NOT NULL DEFAULT '',
  query_spec    TEXT NOT NULL CHECK (json_valid(query_spec)),
  spec_version  INTEGER NOT NULL DEFAULT 1,
  timezone      TEXT,
  created_by    INTEGER REFERENCES users(id),
  deleted_at    TEXT,
  deleted_by    TEXT,
  created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  updated_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX insights_project ON insights (project_id) WHERE deleted_at IS NULL;

CREATE TABLE dashboards (
  id          INTEGER PRIMARY KEY,
  project_id  INTEGER NOT NULL REFERENCES projects(id),
  name        TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  tags        TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(tags)),
  certified   INTEGER NOT NULL DEFAULT 0,
  owner_name  TEXT,
  template    TEXT,
  layout      TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(layout)),
  filters     TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(filters)),
  timezone    TEXT,
  share_token TEXT UNIQUE,
  created_by  INTEGER REFERENCES users(id),
  deleted_at  TEXT,
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  updated_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX dashboards_project ON dashboards (project_id) WHERE deleted_at IS NULL;

CREATE TABLE subscriptions (
  id            INTEGER PRIMARY KEY,
  project_id    INTEGER NOT NULL REFERENCES projects(id),
  target_type   TEXT NOT NULL CHECK (target_type IN ('dashboard','insight')),
  target_id     INTEGER NOT NULL,
  frequency     TEXT NOT NULL CHECK (frequency IN ('daily','weekly','monthly')),
  hour          INTEGER NOT NULL CHECK (hour BETWEEN 0 AND 23),
  weekday       INTEGER NOT NULL DEFAULT 1 CHECK (weekday BETWEEN 1 AND 7),
  day_of_month  INTEGER NOT NULL DEFAULT 1 CHECK (day_of_month BETWEEN 1 AND 28),
  channel       TEXT NOT NULL CHECK (channel IN ('email','slack')),
  recipients    TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(recipients)),
  webhook_url   TEXT,
  next_run_at   TEXT NOT NULL,
  last_sent_at  TEXT,
  last_error    TEXT,
  failures      INTEGER NOT NULL DEFAULT 0,
  owner_name    TEXT,
  deleted_at    TEXT,
  created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  updated_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX subscriptions_due ON subscriptions (next_run_at) WHERE deleted_at IS NULL;
