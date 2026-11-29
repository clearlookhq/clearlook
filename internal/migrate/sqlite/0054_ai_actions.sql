-- 0054_ai_actions.sql: every change an AI app made, after the person confirmed it (AI agents PRD 4.3):
-- who, which app, which tool, the values they confirmed, and what was made. Undo for 7 days.
CREATE TABLE ai_actions (
  id             TEXT PRIMARY KEY,
  user_id        INTEGER NOT NULL,
  project_id     INTEGER NOT NULL,
  client         TEXT NOT NULL,
  tool           TEXT NOT NULL,
  confirmed_json TEXT NOT NULL,
  result_ref     TEXT,
  undo_until     TEXT,
  undone_at      TEXT,
  created_at     TEXT NOT NULL
);
CREATE INDEX ai_actions_project ON ai_actions (project_id, created_at);
