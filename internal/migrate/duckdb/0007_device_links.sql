-- 0007_device_links.sql: who each device belongs to, kept as a table (filled at ingest in the same
-- transaction as the events) instead of regrouping every event by device on every question. Only
-- devices that were ever signed in have a row. The full statistics (how many users a device saw)
-- stay a view, read for one person's devices only.
CREATE TABLE device_links (
  project_id  UBIGINT NOT NULL,
  environment VARCHAR NOT NULL,
  device_id   VARCHAR NOT NULL,
  user_id     VARCHAR NOT NULL,   -- the first user seen on the device
  first_at    TIMESTAMP NOT NULL,
  last_at     TIMESTAMP NOT NULL,
  PRIMARY KEY (project_id, environment, device_id)
);
INSERT INTO device_links
SELECT project_id, environment, device_id, arg_min(user_id, timestamp), min(timestamp), max(timestamp)
FROM events WHERE user_id != '' AND device_id != '' AND NOT is_bot
GROUP BY project_id, environment, device_id;

CREATE OR REPLACE VIEW device_owner AS
SELECT d.project_id, d.environment, d.device_id, coalesce(a.to_user_id, d.user_id) AS user_id, d.first_at AS first_linked, d.last_at AS last_linked
FROM device_links d
LEFT JOIN user_aliases a ON a.project_id = d.project_id AND a.environment = d.environment AND a.from_user_id = d.user_id;

-- the expensive one, for a single person's devices (how many users each device has seen)
CREATE VIEW device_owner_stats AS
SELECT project_id, environment, device_id, count(DISTINCT user_id) AS users
FROM events WHERE user_id != '' AND device_id != '' AND NOT is_bot
GROUP BY project_id, environment, device_id;
