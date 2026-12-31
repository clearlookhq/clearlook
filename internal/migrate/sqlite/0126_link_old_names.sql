-- 0126 (SQLite): a renamed link keeps answering on its old names, for good, so printed QR codes
-- and posted links never break. An old name can't be given to another link while it points here.
CREATE TABLE IF NOT EXISTS link_old_names (
  domain  TEXT NOT NULL,
  slug    TEXT NOT NULL,
  link_id TEXT NOT NULL,
  at      TEXT NOT NULL,
  PRIMARY KEY (domain, slug)
);
CREATE INDEX IF NOT EXISTS link_old_names_link ON link_old_names (link_id);
