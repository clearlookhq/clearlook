-- 0058_vercel_drains.sql: the log and trace drains the Vercel integration made for a linked project
-- (optional, billed to the user by Vercel), and the secret Vercel signs their deliveries with.
ALTER TABLE vercel_links ADD COLUMN log_drain_id TEXT NOT NULL DEFAULT '';
ALTER TABLE vercel_links ADD COLUMN trace_drain_id TEXT NOT NULL DEFAULT '';
ALTER TABLE vercel_links ADD COLUMN drain_secret TEXT NOT NULL DEFAULT '';
