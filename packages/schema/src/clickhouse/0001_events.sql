-- 0001_events.sql
CREATE TABLE IF NOT EXISTS events
(
    id                    UUID,                               -- client UUIDv7, idempotency key
    project_id            UInt64,
    environment           LowCardinality(String) DEFAULT 'production',
    event                 LowCardinality(String),
    timestamp             DateTime64(3, 'UTC') CODEC(DoubleDelta, ZSTD(1)),
    client_timestamp      DateTime64(3, 'UTC') CODEC(DoubleDelta, ZSTD(1)),
    received_at           DateTime64(3, 'UTC') CODEC(DoubleDelta, ZSTD(1)),
    ts_status             Enum8('ok' = 0, 'skew_corrected' = 1, 'future_clamped' = 2, 'imported' = 3),
    device_id             String,                             -- anonymous id or consent-free visitor hash
    user_id               String DEFAULT '',                  -- set only by identify or a server call
    session_id            String DEFAULT '',
    tracking_mode         Enum8('consent_free' = 0, 'identified' = 1),
    account_ids           Map(LowCardinality(String), String), -- group type -> account id
    properties            JSON(
                              max_dynamic_paths = 1024,
                              `$current_url` String,
                              `$pathname` String,
                              `$referrer` String,
                              `$screen_width` UInt16
                          ),
    properties_null_keys  Array(LowCardinality(String)),
    -- enrichment written by capture and worker
    country_code          LowCardinality(FixedString(2)),
    region_code           LowCardinality(String),
    city                  LowCardinality(String),
    browser               LowCardinality(String),
    browser_version       LowCardinality(String),
    os                    LowCardinality(String),
    os_version            LowCardinality(String),
    device_type           LowCardinality(String),
    referrer_domain       LowCardinality(String),
    channel               LowCardinality(String),
    utm_source            LowCardinality(String),
    utm_medium            LowCardinality(String),
    utm_campaign          String,
    is_bot                Bool DEFAULT false,
    lib                   LowCardinality(String),
    lib_version           LowCardinality(String),
    ip                    Nullable(String),                   -- NULL unless the project enabled IP storage
    batch_id              UUID,
    -- materialized columns for hot paths
    pathname              String MATERIALIZED properties.`$pathname`,
    host                  LowCardinality(String) MATERIALIZED domain(properties.`$current_url`),
    INDEX idx_id          id          TYPE bloom_filter(0.001) GRANULARITY 4,
    INDEX idx_user        user_id     TYPE bloom_filter(0.01)  GRANULARITY 4,
    INDEX idx_session     session_id  TYPE bloom_filter(0.01)  GRANULARITY 4,
    INDEX idx_pathname    pathname    TYPE bloom_filter(0.01)  GRANULARITY 4
)
ENGINE = MergeTree
PARTITION BY toYYYYMM(timestamp)
ORDER BY (project_id, environment, toDate(timestamp), event, cityHash64(device_id), timestamp)
SAMPLE BY cityHash64(device_id)
SETTINGS non_replicated_deduplication_window = 1000,
         enable_block_number_column = 1;
