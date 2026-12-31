-- 0107_share_cards.sql: pictures of a site's numbers, made to post (Share Cards PRD, SC-1). The
-- numbers are frozen in snapshot when the card is made; a card is never edited, only taken back.
CREATE TABLE share_cards (
  id               TEXT PRIMARY KEY,                       -- crd_...
  code             TEXT NOT NULL UNIQUE,                   -- 9 letters and digits, random, printed on the card
  project_id       INTEGER NOT NULL REFERENCES projects(id),
  created_by       INTEGER,                                -- the person; null for an agent's key
  type             TEXT NOT NULL CHECK (type IN ('weekly','milestone','single','growth','revenue','customer_proof')),
  snapshot_json    TEXT NOT NULL,
  options_json     TEXT NOT NULL,                          -- size, theme, how much of a number shows, caption, site name, link
  template_version TEXT NOT NULL,                          -- so a kept card always draws the same
  hosted           INTEGER NOT NULL DEFAULT 0,             -- made on Clearlook's own service: may say Verified
  indexed          INTEGER NOT NULL DEFAULT 0,             -- the owner lets search engines list its page
  revoked_at       TEXT,
  views            INTEGER NOT NULL DEFAULT 0,             -- opens of its page, a number and nothing else
  created_at       TEXT NOT NULL
);
CREATE INDEX share_cards_project ON share_cards (project_id, created_at);
