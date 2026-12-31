-- 0086_staff_sessions.sql: admin sessions already announced by email (admin spec AD-1). Kept in the
-- database, not in memory, so a restart or a refresh never sends the "Admin sign-in" email again
-- for the same sign-in.
CREATE TABLE staff_sessions (
  session_id BLOB PRIMARY KEY,
  user_id    INTEGER NOT NULL,
  at         TEXT NOT NULL
);
-- sessions already open when this ships were announced before (in memory): don't announce them again
INSERT OR IGNORE INTO staff_sessions (session_id, user_id, at)
SELECT id, user_id, strftime('%Y-%m-%dT%H:%M:%fZ','now') FROM sessions WHERE revoked_at IS NULL AND method = 'passkey';
