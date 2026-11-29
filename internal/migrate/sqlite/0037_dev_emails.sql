-- 0037_dev_emails.sql: "Send to my developer" (PRD 34.5.4) emails, for the daily limit
CREATE TABLE connect_emails (
  project_id INTEGER NOT NULL REFERENCES projects(id),
  sent_by    INTEGER,
  sent_at    TEXT NOT NULL
);
CREATE INDEX connect_emails_project ON connect_emails (project_id, sent_at);
