-- 0056_releases.sql: deploys as releases (go-to-market PRD 4). A release was only "a version an error
-- named"; now it also carries where it came from (script, api, cli, github, vercel), the commit, the
-- environment and when it was ready, which is the moment investigations line changes up against.
ALTER TABLE releases ADD COLUMN commit_sha TEXT;
ALTER TABLE releases ADD COLUMN commit_message TEXT;
ALTER TABLE releases ADD COLUMN branch TEXT;
ALTER TABLE releases ADD COLUMN environment TEXT NOT NULL DEFAULT 'production';
ALTER TABLE releases ADD COLUMN provider TEXT NOT NULL DEFAULT 'errors';
ALTER TABLE releases ADD COLUMN provider_id TEXT;
ALTER TABLE releases ADD COLUMN url TEXT;
ALTER TABLE releases ADD COLUMN author TEXT;          -- a name only, never an email
ALTER TABLE releases ADD COLUMN status TEXT NOT NULL DEFAULT 'ready';
ALTER TABLE releases ADD COLUMN ready_at TEXT;
CREATE UNIQUE INDEX releases_provider ON releases (project_id, provider, provider_id) WHERE provider_id IS NOT NULL;
CREATE INDEX releases_when ON releases (project_id, coalesce(ready_at, first_seen));
