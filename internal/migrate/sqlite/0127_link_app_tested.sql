-- 0127 (SQLite): when an app's owner last ran Test my setup, so Clearlook's own funnel can count it
-- (selftrack sends link_setup_tested once per app).
ALTER TABLE link_apps ADD COLUMN tested_at TEXT;
