-- 0005_people.sql: who an event belongs to, and people's and accounts' properties, read from the
-- events themselves (PRD 7.4). ClickHouse keeps these as tables filled at ingest; in tiny mode they are
-- views, so a link, a property or an erasure never needs a second write to stay right.

-- the user each device was first seen signed in as
CREATE VIEW device_owner AS
SELECT project_id, environment, device_id,
       arg_min(user_id, timestamp) AS user_id,
       count(DISTINCT user_id) AS users,
       min(timestamp) AS first_linked,
       max(timestamp) AS last_linked
FROM events
WHERE user_id != '' AND device_id != '' AND NOT is_bot
GROUP BY project_id, environment, device_id;

-- one row per value set: $set keeps the newest, $set_once and location the oldest
CREATE VIEW person_properties AS
SELECT project_id, environment, user_id, k AS key, 'set' AS mode,
       CAST(json_extract(properties, '$."$set"."' || k || '"') AS VARCHAR) AS value, timestamp AS set_at, event AS source_event
FROM (SELECT project_id, environment, user_id, properties, timestamp, event, unnest(json_keys(properties, '$."$set"')) AS k
      FROM events WHERE user_id != '' AND properties LIKE '%"$set"%' AND json_type(properties, '$."$set"') = 'OBJECT')
UNION ALL
SELECT project_id, environment, user_id, k, 'once',
       CAST(json_extract(properties, '$."$set_once"."' || k || '"') AS VARCHAR), timestamp, event
FROM (SELECT project_id, environment, user_id, properties, timestamp, event, unnest(json_keys(properties, '$."$set_once"')) AS k
      FROM events WHERE user_id != '' AND properties LIKE '%"$set_once"%' AND json_type(properties, '$."$set_once"') = 'OBJECT')
UNION ALL
SELECT project_id, environment, user_id, '$initial_country', 'once', CAST(to_json(country_code) AS VARCHAR), timestamp, event
FROM events WHERE user_id != '' AND country_code != ''
UNION ALL
SELECT project_id, environment, user_id, '$initial_city', 'once', CAST(to_json(city) AS VARCHAR), timestamp, event
FROM events WHERE user_id != '' AND city != '';

-- $groupidentify sets an account's properties, the newest value wins
CREATE VIEW account_properties AS
SELECT project_id, environment, account_type, account_id, k AS key,
       CAST(json_extract(properties, '$."$group_set"."' || k || '"') AS VARCHAR) AS value, timestamp AS set_at, event AS source_event
FROM (SELECT project_id, environment, properties, timestamp, event,
             json_extract_string(properties, '$."$group_type"') AS account_type,
             json_extract_string(properties, '$."$group_key"') AS account_id,
             unnest(json_keys(properties, '$."$group_set"')) AS k
      FROM events WHERE event = '$groupidentify' AND json_type(properties, '$."$group_set"') = 'OBJECT')
WHERE coalesce(account_type, '') != '' AND coalesce(account_id, '') != '';

-- when each person first did each event (people known across visits only)
CREATE VIEW person_first_seen AS
SELECT project_id, environment, event, CASE WHEN user_id != '' THEN user_id ELSE device_id END AS person, min(timestamp) AS first_at
FROM events
WHERE NOT is_bot AND (user_id != '' OR tracking_mode = 'identified')
GROUP BY project_id, environment, event, person;
