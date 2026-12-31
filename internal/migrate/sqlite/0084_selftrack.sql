-- 0084_selftrack.sql: Clearlook on Clearlook (admin spec AD-0). Each fact about our own funnel
-- (an account confirmed, a site added, its first event…) is sent to the internal project once;
-- this remembers which. kind 'baseline' marks the first run, which sends nothing.
CREATE TABLE selftrack_seen (
  kind TEXT NOT NULL,
  ref  TEXT NOT NULL,
  at   TEXT NOT NULL,
  PRIMARY KEY (kind, ref)
);
