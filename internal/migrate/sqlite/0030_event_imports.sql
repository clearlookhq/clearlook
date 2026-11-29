-- 0030_event_imports.sql: imports that run in the background (PostHog, Mixpanel, Amplitude event history; Bitly, Dub links)
ALTER TABLE web_imports ADD COLUMN status TEXT NOT NULL DEFAULT 'done' CHECK (status IN ('running','done','failed'));
ALTER TABLE web_imports ADD COLUMN error TEXT;
ALTER TABLE web_imports ADD COLUMN kind TEXT NOT NULL DEFAULT 'daily' CHECK (kind IN ('daily','events','links'));
ALTER TABLE web_imports ADD COLUMN duplicates INTEGER NOT NULL DEFAULT 0;
ALTER TABLE web_imports ADD COLUMN finished_at TEXT;

-- links an import made, and the address each had before, for the mapping download and undo
CREATE TABLE import_links (
  import_id  TEXT NOT NULL REFERENCES web_imports(id) ON DELETE CASCADE,
  link_id    TEXT NOT NULL,
  original   TEXT NOT NULL,
  kept_name  INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (import_id, link_id)
);
