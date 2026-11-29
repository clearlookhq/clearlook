-- ingest ledger used by the sweeper / reconciler
CREATE TABLE IF NOT EXISTS ingest_batches
(
    project_id   UInt64,
    batch_id     UUID,
    object_key   String,
    event_count  UInt32,
    processed_at DateTime64(3, 'UTC')
)
ENGINE = ReplacingMergeTree(processed_at)
PARTITION BY toYYYYMMDD(processed_at)
ORDER BY (project_id, batch_id)
TTL toDateTime(processed_at) + INTERVAL 14 DAY;
