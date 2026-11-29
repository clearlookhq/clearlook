-- 0024_issue_assignee.sql: who owns an error issue (one person, every environment)
ALTER TABLE issues ADD COLUMN assignee_id INTEGER REFERENCES users(id) ON DELETE SET NULL;
CREATE INDEX issues_assignee ON issues(project_id, assignee_id) WHERE assignee_id IS NOT NULL;
