-- 0040_verified_domains.sql: domains an organisation has proven it controls (PRD 31.5). One token
-- per organisation and base domain; a DNS TXT proof covers the base domain and its subdomains, a
-- file or meta tag proof only the exact host. Verified passive security checks need one.
CREATE TABLE verified_domains (
  id              INTEGER PRIMARY KEY,
  organisation_id INTEGER NOT NULL REFERENCES organisations(id),
  domain          TEXT NOT NULL,           -- the base domain (dns) or the exact host (file, meta)
  token           TEXT NOT NULL,
  method          TEXT,                    -- dns | file | meta, once verified
  state           TEXT NOT NULL DEFAULT 'pending', -- pending | verified | lapsed
  created_at      TEXT NOT NULL,
  verified_at     TEXT,
  last_check_at   TEXT,
  fails           INTEGER NOT NULL DEFAULT 0, -- consecutive failed daily re-checks
  last_error      TEXT,
  evidence        TEXT,                    -- which resolvers or URL answered
  UNIQUE (organisation_id, domain)
);
