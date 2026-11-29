-- 0006_person_first_seen.sql : when each recognisable person first did each event (PRD 10.5)
-- First-time retention cohorts need the earliest event across all data, not just the range;
-- this keeps it small instead of scanning every event. Only people who can be recognised
-- across days are kept: an identified user, or a device id set by the SDK (consent-free
-- visitor ids rotate daily and cannot return).
CREATE TABLE IF NOT EXISTS person_first_seen
(
    project_id   UInt64,
    environment  LowCardinality(String),
    event        LowCardinality(String),
    person       String,
    first_at     SimpleAggregateFunction(min, DateTime64(3, 'UTC'))
)
ENGINE = AggregatingMergeTree
ORDER BY (project_id, environment, event, person);

CREATE MATERIALIZED VIEW IF NOT EXISTS person_first_seen_mv TO person_first_seen AS
SELECT project_id, environment, event, if(user_id != '', user_id, device_id) AS person, min(timestamp) AS first_at
FROM events
WHERE NOT is_bot AND (user_id != '' OR tracking_mode = 'identified')
GROUP BY project_id, environment, event, person;

-- backfill what is already stored (the view only sees new inserts)
INSERT INTO person_first_seen
SELECT project_id, environment, event, if(user_id != '', user_id, device_id) AS person, min(timestamp) AS first_at
FROM events
WHERE NOT is_bot AND (user_id != '' OR tracking_mode = 'identified')
GROUP BY project_id, environment, event, person;
