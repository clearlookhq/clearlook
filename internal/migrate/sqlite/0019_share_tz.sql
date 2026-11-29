-- 0019_share_tz.sql: a share link can show its charts in another timezone (PRD 9.12, WA-27)
ALTER TABLE web_shares ADD COLUMN timezone TEXT;
