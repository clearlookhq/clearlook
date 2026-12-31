-- 0120 (SQLite): destination screening (Deep Links PRD A12, DL-41). Each site a link goes to is
-- checked once for the whole server: reputation, signals in its name and page, and the server's own
-- model. Known phishing is blocked; anything uncertain waits for a person, with its links held.
CREATE TABLE destination_screens (
  site          TEXT PRIMARY KEY,        -- the registrable domain, like shop.example or user.github.io
  state         TEXT NOT NULL,           -- checking | clean | review | blocked
  source        TEXT,                    -- reputation | model | signals | person
  verdict       TEXT,                    -- the model's answer: safe | phishing | unsure
  reason        TEXT,                    -- why, in words
  signals_json  TEXT NOT NULL DEFAULT '[]',
  sample_url    TEXT NOT NULL,           -- the first address seen on this site
  page_title    TEXT,
  tries         INTEGER NOT NULL DEFAULT 0,
  created_at    TEXT NOT NULL,
  checked_at    TEXT,
  decided_at    TEXT,
  decided_by    INTEGER
);
CREATE INDEX destination_screens_state ON destination_screens (state, created_at);

-- links held until their sites are cleared; a link with several pages waits for all of them
CREATE TABLE destination_holds (
  link_id  TEXT NOT NULL,
  site     TEXT NOT NULL,
  PRIMARY KEY (link_id, site)
);
CREATE INDEX destination_holds_site ON destination_holds (site);
