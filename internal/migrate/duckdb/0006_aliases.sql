-- 0006_aliases.sql: manual person merges (PRD 7.5). The source of truth is user_aliases in meta.db;
-- this copy is rewritten from it whenever a link changes, so queries can resolve merged people.
CREATE TABLE user_aliases (
  project_id   UBIGINT NOT NULL,
  environment  VARCHAR NOT NULL,
  from_user_id VARCHAR NOT NULL,
  to_user_id   VARCHAR NOT NULL
);

-- the user each device was first seen signed in as, after merges
CREATE OR REPLACE VIEW device_owner AS
SELECT d.project_id, d.environment, d.device_id, coalesce(a.to_user_id, d.user_id) AS user_id, d.users, d.first_linked, d.last_linked
FROM (SELECT project_id, environment, device_id, arg_min(user_id, timestamp) AS user_id, count(DISTINCT user_id) AS users,
             min(timestamp) AS first_linked, max(timestamp) AS last_linked
      FROM events WHERE user_id != '' AND device_id != '' AND NOT is_bot
      GROUP BY project_id, environment, device_id) d
LEFT JOIN user_aliases a ON a.project_id = d.project_id AND a.environment = d.environment AND a.from_user_id = d.user_id;

CREATE OR REPLACE VIEW person_first_seen AS
SELECT e.project_id, e.environment, e.event,
       CASE WHEN e.user_id != '' THEN coalesce(a.to_user_id, e.user_id) ELSE e.device_id END AS person, min(e.timestamp) AS first_at
FROM events e
LEFT JOIN user_aliases a ON a.project_id = e.project_id AND a.environment = e.environment AND a.from_user_id = e.user_id
WHERE NOT e.is_bot AND (e.user_id != '' OR e.tracking_mode = 'identified')
GROUP BY 1, 2, 3, 4;
