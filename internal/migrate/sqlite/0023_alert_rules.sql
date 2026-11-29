-- 0023_alert_rules.sql: "Tell me when" (alert rules). A project has no rows until someone changes a
-- rule; until then every rule uses its default. Each check a detector runs is kept for 14 days with
-- its value, the usual value and what happened, so a missed or noisy alert can be explained.
CREATE TABLE alert_rules (
  project_id  INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  kind        TEXT NOT NULL,
  enabled     INTEGER NOT NULL,
  params      TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(params)),
  updated_by  INTEGER REFERENCES users(id),
  updated_at  TEXT NOT NULL,
  PRIMARY KEY (project_id, kind)
);

CREATE TABLE alert_rule_checks (
  project_id  INTEGER NOT NULL,
  kind        TEXT NOT NULL,
  subject     TEXT NOT NULL DEFAULT '',   -- a goal id for goal drops, else ''
  at          TEXT NOT NULL,
  value       REAL,
  usual       REAL,
  threshold   REAL,
  outcome     TEXT NOT NULL CHECK (outcome IN ('ok','firing','resolved','learning','failed')),
  note        TEXT NOT NULL DEFAULT ''
);
CREATE INDEX alert_rule_checks_recent ON alert_rule_checks(project_id, kind, at);
