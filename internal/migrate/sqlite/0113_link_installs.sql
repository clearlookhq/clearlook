-- 0113 (SQLite): installs from a link's click (Deep Links PRD DL-8). Google Play hands the app the
-- click it came from; the same click used for many installs still opens the link, but counts once.
CREATE TABLE link_installs (
  click_id    TEXT PRIMARY KEY,
  link_id     TEXT NOT NULL,
  project_id  INTEGER NOT NULL REFERENCES projects(id),
  uses        INTEGER NOT NULL DEFAULT 1,
  first_at    TEXT NOT NULL,
  last_at     TEXT NOT NULL
);
CREATE INDEX link_installs_link ON link_installs(link_id);
