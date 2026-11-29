-- 0022_replay_threads.sql: replies and reactions on recording comments (SR-30)
ALTER TABLE replay_comments ADD COLUMN parent_id TEXT;
CREATE INDEX replay_comments_parent ON replay_comments (parent_id) WHERE parent_id IS NOT NULL;

CREATE TABLE replay_comment_reactions (
  comment_id TEXT NOT NULL REFERENCES replay_comments(id) ON DELETE CASCADE,
  user_id    INTEGER NOT NULL REFERENCES users(id),
  emoji      TEXT NOT NULL,
  created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  PRIMARY KEY (comment_id, user_id, emoji)
);
