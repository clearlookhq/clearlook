-- 0034_quotas.sql: per-team limits on the shared free instance (PRD 34.4.3). Self-hosted installs
-- have none. A row in tenant_quotas overrides a default for one team (the operator grants it);
-- org_usage counts events per team and UTC month (analytics events, error events, link clicks).

CREATE TABLE tenant_quotas (
  organisation_id INTEGER PRIMARY KEY REFERENCES organisations(id),
  events_month    INTEGER,
  projects        INTEGER,
  monitors        INTEGER,
  monitor_min_s   INTEGER,
  status_pages    INTEGER,
  links           INTEGER,
  seats           INTEGER,
  replay_mb       INTEGER,
  updated_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

CREATE TABLE org_usage (
  organisation_id INTEGER NOT NULL REFERENCES organisations(id),
  month           TEXT NOT NULL,              -- 2026-11
  events          INTEGER NOT NULL DEFAULT 0,
  warned_at       TEXT,                        -- 80% email sent
  over_at         TEXT,                        -- reached 100%: the 7-day grace starts; events after this are over quota
  blocked_at      TEXT,                        -- grace ended: capture answers 429 quota_exceeded
  PRIMARY KEY (organisation_id, month)
);
