-- 0002_sessions.sql : one row per session, built by a materialized view
CREATE TABLE IF NOT EXISTS sessions
(
    project_id        UInt64,
    environment       LowCardinality(String),
    session_id        String,
    start_date        Date,
    device_id         SimpleAggregateFunction(any, String),
    user_id           SimpleAggregateFunction(max, String),
    started_at        SimpleAggregateFunction(min, DateTime64(3, 'UTC')),
    ended_at          SimpleAggregateFunction(max, DateTime64(3, 'UTC')),
    pageviews         SimpleAggregateFunction(sum, UInt64),
    interactive_events SimpleAggregateFunction(sum, UInt64),
    events            SimpleAggregateFunction(sum, UInt64),
    errors            SimpleAggregateFunction(sum, UInt64),
    entry_url         AggregateFunction(argMin, String, DateTime64(3, 'UTC')),
    exit_url          AggregateFunction(argMax, String, DateTime64(3, 'UTC')),
    referrer_domain   AggregateFunction(argMin, String, DateTime64(3, 'UTC')),
    channel           AggregateFunction(argMin, String, DateTime64(3, 'UTC')),
    utm_source        AggregateFunction(argMin, String, DateTime64(3, 'UTC')),
    country_code      SimpleAggregateFunction(any, FixedString(2)),
    device_type       SimpleAggregateFunction(any, String),
    browser           SimpleAggregateFunction(any, String),
    has_replay        SimpleAggregateFunction(max, UInt8)
)
ENGINE = AggregatingMergeTree
PARTITION BY toYYYYMM(start_date)
ORDER BY (project_id, environment, start_date, session_id);

CREATE MATERIALIZED VIEW IF NOT EXISTS sessions_mv TO sessions AS
SELECT
    project_id, environment, session_id,
    toDate(min(timestamp))                                   AS start_date,
    any(device_id)                                           AS device_id,
    max(user_id)                                             AS user_id,
    min(timestamp)                                           AS started_at,
    max(timestamp)                                           AS ended_at,
    countIf(event = '$pageview')                             AS pageviews,
    countIf(event NOT IN ('$pageview', '$pageleave', '$heartbeat')) AS interactive_events,
    count()                                                  AS events,
    countIf(event = '$exception')                            AS errors,
    argMinState(pathname, timestamp)                         AS entry_url,
    argMaxIfState(pathname, timestamp, event = '$pageview')  AS exit_url,
    argMinState(referrer_domain, timestamp)                  AS referrer_domain,
    argMinState(channel, timestamp)                          AS channel,
    argMinState(utm_source, timestamp)                       AS utm_source,
    any(country_code)                                        AS country_code,
    any(device_type)                                         AS device_type,
    any(browser)                                             AS browser,
    0                                                        AS has_replay
FROM events
WHERE session_id != '' AND NOT is_bot
GROUP BY project_id, environment, session_id;
