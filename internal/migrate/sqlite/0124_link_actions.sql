-- 0124 (SQLite): what each linkable screen is called for AI assistants (Deep Links PRD A11, DL-45).
-- The list itself comes from the app's route map (link_routes); this keeps the owner's words.
CREATE TABLE link_actions (
  app_id       TEXT NOT NULL,
  path         TEXT NOT NULL,      -- a route map path, /products/:id
  title        TEXT NOT NULL DEFAULT '',
  description  TEXT NOT NULL DEFAULT '',
  hidden       INTEGER NOT NULL DEFAULT 0,
  updated_at   TEXT NOT NULL,
  PRIMARY KEY (app_id, path)
);
