-- 0078_replay_archive.sql: finished recordings packed into one object in the server's own R2
-- bucket ("Your own Cloudflare" PRD 7.6): one PUT per recording instead of one per chunk.
CREATE TABLE replay_archive (
  project_id  INTEGER NOT NULL,
  session_id  TEXT NOT NULL,
  key         TEXT NOT NULL,
  bytes       INTEGER NOT NULL,
  chunks      INTEGER NOT NULL,
  archived_at TEXT NOT NULL,
  PRIMARY KEY (project_id, session_id)
);
