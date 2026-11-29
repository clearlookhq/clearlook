-- 0036_abuse.sql: abuse reports for anything a team publishes on the shared instance, and the
-- operator's actions on them (PRD 34.4.7). Reports for status pages join those for short links.
ALTER TABLE abuse_reports ADD COLUMN kind TEXT NOT NULL DEFAULT 'link' CHECK (kind IN ('link','status_page','other'));
ALTER TABLE abuse_reports ADD COLUMN status_page_id TEXT;
ALTER TABLE abuse_reports ADD COLUMN details TEXT;
ALTER TABLE abuse_reports ADD COLUMN state TEXT NOT NULL DEFAULT 'open' CHECK (state IN ('open','actioned','dismissed'));
ALTER TABLE abuse_reports ADD COLUMN action TEXT;         -- take_down | suspend | dismiss | restore
ALTER TABLE abuse_reports ADD COLUMN resolved_at TEXT;
ALTER TABLE abuse_reports ADD COLUMN resolved_by INTEGER;
CREATE INDEX abuse_reports_open ON abuse_reports (state, created_at);

-- a page taken down stops being served; its team sees why
ALTER TABLE status_pages ADD COLUMN taken_down_at TEXT;

-- a suspended team keeps its data and can still sign in and export, but nothing it publishes
-- is served and nothing new is collected
ALTER TABLE organisations ADD COLUMN suspended_at TEXT;
ALTER TABLE organisations ADD COLUMN suspended_reason TEXT;
