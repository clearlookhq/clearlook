-- 0117 (SQLite): link.conversion webhooks are sent once each (Deep Links PRD DL-22).
CREATE TABLE link_conversions_sent (
  project_id INTEGER NOT NULL,
  link_id    TEXT NOT NULL,
  key        TEXT NOT NULL,               -- signed_in:<device> or paid:<provider>/<payment id>
  created_at TEXT NOT NULL,
  PRIMARY KEY (project_id, link_id, key)
);
