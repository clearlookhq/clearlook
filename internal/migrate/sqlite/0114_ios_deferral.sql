-- 0114 (SQLite): iPhone installs from a link, opt in (Deep Links PRD DL-9, P1). Off by default.
-- When on, the iPhone page's App Store button copies the link on the person's tap, and the app reads
-- it once on its first launch. Nothing about the phone is matched, ever.
ALTER TABLE link_apps ADD COLUMN ios_deferral INTEGER NOT NULL DEFAULT 0;
