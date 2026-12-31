-- 0092_bio_pages.sql (SQLite): a link-in-bio page per project, served at /@{handle}. Each button is a
-- tracked short link in `links` (slug "@handle/<button id>", tag "bio"); contact details (phone,
-- email, message) live only here and in those links' destinations, never in events.
CREATE TABLE bio_pages (
  project_id    INTEGER PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
  handle        TEXT NOT NULL UNIQUE,              -- lower-case, [a-z0-9_]{3,30}
  domain        TEXT NOT NULL DEFAULT '',          -- '' = the instance host; else a live link domain
  display_name  TEXT NOT NULL DEFAULT '',
  bio           TEXT NOT NULL DEFAULT '',
  buttons       TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(buttons)),
  created_at    TEXT NOT NULL,
  updated_at    TEXT NOT NULL
);
