-- 0006_batch_kind.sql: the batch index remembers what a batch holds, so a restart requeues error
-- batches to the error pipeline and event batches to analytics.
ALTER TABLE batch_log_index ADD COLUMN kind TEXT NOT NULL DEFAULT 'events';
