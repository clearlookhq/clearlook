-- 0082_inbox.sql: the in-app inbox (bell). Every alert shows in the inbox of everyone who can see
-- its project; this keeps each person's read and archived marks. Important alerts (warning and
-- critical) sit under Inbox, the rest (info) under General; only important ones also go to email
-- and the other channels by default.
CREATE TABLE inbox_state (
  user_id     INTEGER NOT NULL,
  alert_id    TEXT NOT NULL,
  read_at     TEXT,
  archived_at TEXT,
  PRIMARY KEY (user_id, alert_id)
);
CREATE INDEX alerts_inbox ON alerts (project_id, last_at);
