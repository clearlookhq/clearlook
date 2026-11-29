-- 0008_device_owner_fix.sql : 0007's device_owner reused the column name as an alias
-- (argMin(user_id, ...) AS user_id), which ClickHouse reads as a nested aggregate.
CREATE OR REPLACE DICTIONARY device_owner
(
    project_id   UInt64,
    environment  String,
    device_id    String,
    user_id      String,
    users        UInt64
)
PRIMARY KEY project_id, environment, device_id
SOURCE(CLICKHOUSE(USER '{{user}}' PASSWORD '{{password}}' QUERY 'SELECT project_id, environment, device_id, owner AS user_id, n AS users FROM (SELECT project_id, toString(environment) AS environment, device_id, argMin(user_id, linked_at) AS owner, uniqExact(user_id) AS n FROM {{database}}.device_user_links FINAL WHERE is_deleted = 0 GROUP BY project_id, environment, device_id)'))
LAYOUT(COMPLEX_KEY_HASHED())
LIFETIME(MIN 5 MAX 15);
