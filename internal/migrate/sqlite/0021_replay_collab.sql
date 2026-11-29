-- 0021_replay_collab.sql: sharing, comments and collections for recordings (PRD 11, SR-30)
CREATE TABLE replay_shares (
  id          TEXT PRIMARY KEY,                    -- rsh_...
  project_id  INTEGER NOT NULL REFERENCES projects(id),
  session_id  TEXT NOT NULL,
  token       TEXT NOT NULL UNIQUE,                -- 128 random bits, URL-safe base64
  expires_at  TEXT,                                -- NULL = until revoked
  created_by  INTEGER REFERENCES users(id),
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  revoked_at  TEXT
);
CREATE INDEX replay_shares_session ON replay_shares (project_id, session_id);

CREATE TABLE replay_comments (
  id          TEXT PRIMARY KEY,                    -- rcm_...
  project_id  INTEGER NOT NULL REFERENCES projects(id),
  session_id  TEXT NOT NULL,
  at_ms       INTEGER NOT NULL,                    -- where in the recording
  body        TEXT NOT NULL,
  user_id     INTEGER REFERENCES users(id),
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX replay_comments_session ON replay_comments (project_id, session_id, at_ms);

CREATE TABLE replay_collections (
  id          TEXT PRIMARY KEY,                    -- rcl_...
  project_id  INTEGER NOT NULL REFERENCES projects(id),
  name        TEXT NOT NULL,
  created_by  INTEGER REFERENCES users(id),
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX replay_collections_project ON replay_collections (project_id);

CREATE TABLE replay_collection_items (
  collection_id TEXT NOT NULL REFERENCES replay_collections(id) ON DELETE CASCADE,
  session_id    TEXT NOT NULL,
  added_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  PRIMARY KEY (collection_id, session_id)
);
