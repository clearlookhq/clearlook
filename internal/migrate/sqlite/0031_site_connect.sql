-- 0031_site_connect.sql: site plugins (WordPress first) connect through a popup approval and a
-- one-time code, so nobody copies a key (PRD 34.3, RP-17)
CREATE TABLE site_connect_codes (
  code_hash   BLOB PRIMARY KEY,
  app         TEXT NOT NULL,                 -- 'wordpress'
  user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  project_id  INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  site        TEXT NOT NULL,                 -- the site's home address, as the plugin sent it
  challenge   TEXT NOT NULL,                 -- PKCE S256: the plugin keeps the verifier on its server
  expires_at  TEXT NOT NULL,                 -- 10 minutes
  used_at     TEXT,
  created_at  TEXT NOT NULL
);
