-- 0053_tasks.sql: long AI jobs that run in the background (AI agents PRD 3, SEP-2663). Stored so a
-- client can check on them from a new connection; tied to the person who started them.
CREATE TABLE mcp_tasks (
  id             TEXT PRIMARY KEY,            -- t_ + 26 base32 characters (128 random bits)
  user_id        INTEGER NOT NULL,
  key_id         TEXT NOT NULL DEFAULT '',    -- the connection or key it came through
  tool           TEXT NOT NULL,
  status         TEXT NOT NULL CHECK (status IN ('working','input_required','completed','failed','cancelled')),
  status_message TEXT NOT NULL DEFAULT '',
  result         TEXT,                        -- the tool's result, as JSON, once completed
  error          TEXT,                        -- a JSON-RPC error object, when failed
  ttl_ms         INTEGER NOT NULL,
  created_at     TEXT NOT NULL,
  updated_at     TEXT NOT NULL
);
CREATE INDEX mcp_tasks_user ON mcp_tasks (user_id, created_at);
