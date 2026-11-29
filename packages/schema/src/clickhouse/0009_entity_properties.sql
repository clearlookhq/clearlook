-- 0009_entity_properties.sql : person and account properties, one row per key (PRD 10.9, 10.10)
-- Appended by the worker without reading first, so concurrent batches never overwrite each
-- other. 'set' keeps the newest value (version = event time), 'once' keeps the oldest
-- (version = max minus event time). Each value keeps when it was set and by which event.
-- Replaces the read-merge-write user_profiles / account_profiles rows, which raced.
CREATE TABLE IF NOT EXISTS person_properties
(
    project_id    UInt64,
    environment   LowCardinality(String),
    user_id       String,
    key           String,
    mode          Enum8('set' = 0, 'once' = 1),
    value         String,                      -- JSON encoded
    set_at        DateTime64(3, 'UTC'),
    source_event  LowCardinality(String),
    version       UInt64
)
ENGINE = ReplacingMergeTree(version)
ORDER BY (project_id, environment, user_id, key, mode);

CREATE TABLE IF NOT EXISTS account_properties
(
    project_id    UInt64,
    environment   LowCardinality(String),
    account_type  LowCardinality(String),
    account_id    String,
    key           String,
    value         String,
    set_at        DateTime64(3, 'UTC'),
    source_event  LowCardinality(String),
    version       UInt64
)
ENGINE = ReplacingMergeTree(version)
ORDER BY (project_id, environment, account_type, account_id, key);

-- backfill from stored events
INSERT INTO person_properties
SELECT project_id, environment, user_id, kv.1, 'set', kv.2, timestamp, event, toUInt64(toUnixTimestamp64Milli(timestamp))
FROM events ARRAY JOIN JSONExtractKeysAndValuesRaw(JSONExtractRaw(toJSONString(properties), '$set')) AS kv
WHERE user_id != '' AND JSONHas(toJSONString(properties), '$set');

INSERT INTO person_properties
SELECT project_id, environment, user_id, kv.1, 'once', kv.2, timestamp, event, toUInt64(9223372036854775807 - toUnixTimestamp64Milli(timestamp))
FROM events ARRAY JOIN JSONExtractKeysAndValuesRaw(JSONExtractRaw(toJSONString(properties), '$set_once')) AS kv
WHERE user_id != '' AND JSONHas(toJSONString(properties), '$set_once');

INSERT INTO person_properties
SELECT project_id, environment, user_id, kv.1, 'once', kv.2, first_at, first_event, toUInt64(9223372036854775807 - toUnixTimestamp64Milli(first_at))
FROM (
    SELECT project_id, environment, user_id, min(timestamp) AS first_at, argMin(event, timestamp) AS first_event,
           [('$initial_country', toJSONString(argMinIf(toString(country_code), timestamp, country_code != ''))),
            ('$initial_city', toJSONString(argMinIf(city, timestamp, city != ''))),
            ('$initial_channel', toJSONString(argMinIf(channel, timestamp, channel != '')))] AS kvs
    FROM events WHERE user_id != '' GROUP BY project_id, environment, user_id
) ARRAY JOIN kvs AS kv
WHERE kv.2 != '""';

INSERT INTO account_properties
SELECT project_id, environment, JSONExtractString(j, '$group_type'), JSONExtractString(j, '$group_key'), kv.1, kv.2, timestamp, event, toUInt64(toUnixTimestamp64Milli(timestamp))
FROM (SELECT *, toJSONString(properties) AS j FROM events WHERE event = '$groupidentify')
ARRAY JOIN JSONExtractKeysAndValuesRaw(JSONExtractRaw(j, '$group_set')) AS kv;
