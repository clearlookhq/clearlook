-- 0109_share_card_kinds.sql: the kinds of card planned for later (Share Cards PRD, Card types): the
-- year in review, launch day, first sale, uptime and apps. SQLite can't widen a CHECK, so the table is
-- made again without one: the app knows the kinds, and the next one needs no move.
CREATE TABLE share_cards_next (
  id               TEXT PRIMARY KEY,
  code             TEXT NOT NULL UNIQUE,
  project_id       INTEGER NOT NULL REFERENCES projects(id),
  created_by       INTEGER,
  type             TEXT NOT NULL,
  snapshot_json    TEXT NOT NULL,
  options_json     TEXT NOT NULL,
  template_version TEXT NOT NULL,
  hosted           INTEGER NOT NULL DEFAULT 0,
  indexed          INTEGER NOT NULL DEFAULT 0,
  revoked_at       TEXT,
  views            INTEGER NOT NULL DEFAULT 0,
  created_at       TEXT NOT NULL,
  made_by_app      TEXT
);
INSERT INTO share_cards_next (id, code, project_id, created_by, type, snapshot_json, options_json, template_version, hosted, indexed, revoked_at, views, created_at, made_by_app)
  SELECT id, code, project_id, created_by, type, snapshot_json, options_json, template_version, hosted, indexed, revoked_at, views, created_at, made_by_app FROM share_cards;
DROP TABLE share_cards;
ALTER TABLE share_cards_next RENAME TO share_cards;
CREATE INDEX share_cards_project ON share_cards (project_id, created_at);
