-- 0013_instance.sql: settings the setup wizard saves (secrets sealed with instance.key)
CREATE TABLE instance_settings (
  key   TEXT PRIMARY KEY,
  value BLOB NOT NULL
);
