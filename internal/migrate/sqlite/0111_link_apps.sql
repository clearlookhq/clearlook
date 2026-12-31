-- 0111_link_apps.sql (SQLite): deep links that open an app (Master Plan Now 1, MP-1).
-- A link app is one iOS and/or Android app on one link domain. The domain serves the two files the
-- phones fetch (apple-app-site-association, assetlinks.json), and links made "for an app" open it.
-- Opens and installs are ordinary events ($link_click, $install, $deep_link) in the event
-- store, so sign-ups and revenue per link come from the same session join as every other link.
CREATE TABLE link_apps (
  id                TEXT PRIMARY KEY,                -- app_
  project_id        INTEGER NOT NULL REFERENCES projects(id),
  name              TEXT NOT NULL,
  domain            TEXT NOT NULL,                   -- a live link domain of the project
  android_package   TEXT NOT NULL DEFAULT '',
  android_sha256    TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(android_sha256)), -- AA:BB:… upper case
  ios_bundle_id     TEXT NOT NULL DEFAULT '',
  ios_team_id       TEXT NOT NULL DEFAULT '',
  ios_app_store_id  TEXT NOT NULL DEFAULT '',
  created_at        TEXT NOT NULL,
  updated_at        TEXT NOT NULL,
  deleted_at        TEXT
);
CREATE INDEX link_apps_project ON link_apps(project_id) WHERE deleted_at IS NULL;
CREATE INDEX link_apps_domain ON link_apps(domain) WHERE deleted_at IS NULL;

-- what a link does when it is opened for an app: {app_id, android:{fallback,min_version},
-- ios:{fallback,min_version}, desktop_fallback, social:{title,description,image}}
ALTER TABLE links ADD COLUMN app TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(app));
