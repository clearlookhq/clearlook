-- 0039_setup_codes.sql: "Set up with AI" codes (PRD 41.4.1). A pasted prompt ending in
-- /SKILL.md?code=K7Q2-9M lands the agent in this project for 30 minutes, without a sign-in.
CREATE TABLE setup_codes (
  code_hash  TEXT PRIMARY KEY,
  project_id INTEGER NOT NULL REFERENCES projects(id),
  created_by INTEGER,
  created_at TEXT NOT NULL,
  expires_at TEXT NOT NULL
);
CREATE INDEX setup_codes_project ON setup_codes (project_id, expires_at);
