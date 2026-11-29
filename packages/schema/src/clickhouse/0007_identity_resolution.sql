-- 0007_identity_resolution.sql : who an event belongs to, decided at query time (PRD 7.4, 10.9)
--   an anonymous device belongs to the first user it was linked to (a shared device keeps
--   its anonymous events with that first user and is marked shared);
--   a user id may be linked to another by an admin; the alias is reversible and no event
--   is ever rewritten.

CREATE DICTIONARY IF NOT EXISTS device_owner
(
    project_id   UInt64,
    environment  String,
    device_id    String,
    user_id      String,
    users        UInt64
)
PRIMARY KEY project_id, environment, device_id
SOURCE(CLICKHOUSE(USER '{{user}}' PASSWORD '{{password}}' QUERY 'SELECT project_id, toString(environment) AS environment, device_id, argMin(user_id, linked_at) AS user_id, uniqExact(user_id) AS users FROM {{database}}.device_user_links FINAL WHERE is_deleted = 0 GROUP BY project_id, environment, device_id'))
LAYOUT(COMPLEX_KEY_HASHED())
LIFETIME(MIN 5 MAX 15);

CREATE DICTIONARY IF NOT EXISTS user_alias
(
    project_id    UInt64,
    environment   String,
    from_user_id  String,
    to_user_id    String
)
PRIMARY KEY project_id, environment, from_user_id
SOURCE(CLICKHOUSE(USER '{{user}}' PASSWORD '{{password}}' QUERY 'SELECT project_id, toString(environment) AS environment, from_user_id, to_user_id FROM {{database}}.user_aliases FINAL WHERE is_deleted = 0'))
LAYOUT(COMPLEX_KEY_HASHED())
LIFETIME(MIN 2 MAX 5);

-- counted, never silently skipped (blocked user ids, account type limit, ...)
CREATE TABLE IF NOT EXISTS data_quality
(
    project_id   UInt64,
    environment  LowCardinality(String),
    day          Date,
    kind         LowCardinality(String),
    detail       String,
    count        UInt64
)
ENGINE = SummingMergeTree
ORDER BY (project_id, environment, day, kind, detail);
