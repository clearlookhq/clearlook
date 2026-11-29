-- 0077_site_caps.sql: per-site free caps on the shared instance ("Your own Cloudflare" PRD 7.2).
-- Each site has its own monthly meter per feature (events, errors, replays). At 80% the team is
-- told once; at 100% detail stops and daily totals go on for 7 days (site_totals); then that
-- feature pauses for the site until the month ends. Nothing stored is deleted.
-- tenant_quotas grants now raise the per-site caps for every site of a team.

ALTER TABLE tenant_quotas ADD COLUMN errors_month INTEGER;
ALTER TABLE tenant_quotas ADD COLUMN replays_month INTEGER;
ALTER TABLE tenant_quotas ADD COLUMN experiments INTEGER;

CREATE TABLE site_usage (
  project_id INTEGER NOT NULL,
  feature    TEXT NOT NULL,             -- events | errors | replays
  month      TEXT NOT NULL,             -- 2026-11
  used       INTEGER NOT NULL DEFAULT 0,
  warned_at  TEXT,                      -- 80% told
  over_at    TEXT,                      -- reached 100%: totals only for 7 days
  paused_at  TEXT,                      -- 7 days ended: the feature is paused for the site
  PRIMARY KEY (project_id, feature, month)
);

-- what arrived while a site was over its cap: counted, not stored
CREATE TABLE site_totals (
  project_id INTEGER NOT NULL,
  feature    TEXT NOT NULL,
  day        TEXT NOT NULL,             -- 2026-11-29 (UTC)
  name       TEXT NOT NULL DEFAULT '',  -- the event name for events
  n          INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (project_id, feature, day, name)
);

-- where a site's web analytics live: our server, or the team's own Cloudflare collector
ALTER TABLE projects ADD COLUMN data_mode TEXT NOT NULL DEFAULT 'hosted' CHECK (data_mode IN ('hosted', 'cloudflare'));

-- the safety switch (PRD 7.5): new sites wait here while the server is short of disk or busy
CREATE TABLE site_waitlist (
  id              INTEGER PRIMARY KEY,
  organisation_id INTEGER NOT NULL,
  user_id         INTEGER,
  name            TEXT NOT NULL,
  domain          TEXT NOT NULL DEFAULT '',
  request         TEXT NOT NULL DEFAULT '{}',   -- the create request, replayed when let in
  created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  admitted_at     TEXT,
  project_id      INTEGER
);
CREATE INDEX site_waitlist_open ON site_waitlist (admitted_at, id);

-- our own R2 use per month, for the operator's cost page (PRD 7.7)
CREATE TABLE r2_usage (
  month    TEXT PRIMARY KEY,
  class_a  INTEGER NOT NULL DEFAULT 0,
  class_b  INTEGER NOT NULL DEFAULT 0,
  bytes_in INTEGER NOT NULL DEFAULT 0
);
