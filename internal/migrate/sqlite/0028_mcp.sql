-- 0028_mcp.sql: AI apps reading over MCP (PRD 41): OAuth clients, codes, tokens, and the read audit log

-- clients: registered (DCR), or a CIMD document's URL as the id (fetched, cached here)
CREATE TABLE oauth_clients (
  id             TEXT PRIMARY KEY,             -- the client_id we hand out, or the CIMD URL
  kind           TEXT NOT NULL CHECK (kind IN ('dcr','cimd','preset')),
  name           TEXT NOT NULL,
  redirect_uris  TEXT NOT NULL DEFAULT '[]',
  meta           TEXT NOT NULL DEFAULT '{}',   -- the raw registration or CIMD document
  fetched_at     TEXT,
  created_ip     TEXT,
  created_at     TEXT NOT NULL
);

-- an approved consent, waiting for its code to be swapped for tokens (10 minutes, once)
CREATE TABLE oauth_codes (
  code_hash      BLOB PRIMARY KEY,
  client_id      TEXT NOT NULL,
  user_id        INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  redirect_uri   TEXT NOT NULL,
  challenge      TEXT NOT NULL,
  scopes         TEXT NOT NULL,
  project_ids    TEXT NOT NULL,
  default_project INTEGER,
  resource       TEXT NOT NULL,
  expires_at     TEXT NOT NULL,
  used_at        TEXT
);

-- device flow (RFC 8628): a headless machine shows a code; a person approves it at /device
CREATE TABLE oauth_device_codes (
  device_hash    BLOB PRIMARY KEY,
  user_code      TEXT NOT NULL UNIQUE,
  client_id      TEXT NOT NULL,
  scopes         TEXT NOT NULL,
  resource       TEXT NOT NULL,
  user_id        INTEGER REFERENCES users(id) ON DELETE CASCADE,
  project_ids    TEXT,
  default_project INTEGER,
  status         TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','approved','denied','used')),
  last_poll_at   TEXT,
  expires_at     TEXT NOT NULL
);

-- one connection = one family of tokens; access tokens live an hour, refresh tokens rotate
CREATE TABLE mcp_connections (
  id              INTEGER PRIMARY KEY,
  client_id       TEXT NOT NULL,
  client_name     TEXT NOT NULL,
  user_id         INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  scopes          TEXT NOT NULL,
  project_ids     TEXT NOT NULL,
  default_project INTEGER,
  created_at      TEXT NOT NULL,
  last_used_at    TEXT,
  expires_at      TEXT NOT NULL,              -- absolute: 90 days
  revoked_at      TEXT
);
CREATE TABLE mcp_tokens (
  token_hash     BLOB PRIMARY KEY,
  connection_id  INTEGER NOT NULL REFERENCES mcp_connections(id) ON DELETE CASCADE,
  kind           TEXT NOT NULL CHECK (kind IN ('access','refresh')),
  expires_at     TEXT NOT NULL,
  used_at        TEXT,                         -- a refresh token is spent once; reuse revokes the family
  created_at     TEXT NOT NULL
);
CREATE INDEX mcp_tokens_connection ON mcp_tokens(connection_id);

-- every call, so people can see what their AI read (PRD 41.14 read audit), kept 90 days
CREATE TABLE mcp_calls (
  id             INTEGER PRIMARY KEY,
  at             TEXT NOT NULL,
  user_id        INTEGER,
  connection_id  INTEGER,
  via            TEXT NOT NULL,                -- mcp (OAuth) | personal | service
  client         TEXT,
  project_id     INTEGER,
  tool           TEXT NOT NULL,
  args_hash      TEXT,
  rows           INTEGER,
  bytes          INTEGER,
  ms             INTEGER,
  result         TEXT NOT NULL                 -- ok | the error code
);
CREATE INDEX mcp_calls_user ON mcp_calls(user_id, at);
