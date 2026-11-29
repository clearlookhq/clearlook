-- autocomplete for the question builder (section 6.4.4)
CREATE TABLE IF NOT EXISTS event_names
(
    project_id   UInt64,
    environment  LowCardinality(String),
    event        LowCardinality(String),
    last_seen    SimpleAggregateFunction(max, DateTime64(3, 'UTC')),
    total        SimpleAggregateFunction(sum, UInt64)
)
ENGINE = AggregatingMergeTree
ORDER BY (project_id, environment, event);

CREATE MATERIALIZED VIEW IF NOT EXISTS event_names_mv TO event_names AS
SELECT project_id, environment, event, max(timestamp) AS last_seen, count() AS total
FROM events
GROUP BY project_id, environment, event;
