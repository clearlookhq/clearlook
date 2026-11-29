-- 0072_business_context.sql: what the business is (Databuddy PRD DD-4). An editable brief in
-- markdown, plus the moment a new user gets value (activation) and the one that shows they came
-- back (return). The AI reads all three; retention starts from them.
CREATE TABLE business_context (
  project_id   INTEGER PRIMARY KEY,
  brief        TEXT NOT NULL DEFAULT '',
  activation   TEXT NOT NULL DEFAULT '',
  return_event TEXT NOT NULL DEFAULT '',
  source       TEXT NOT NULL DEFAULT 'you',   -- you | ai (drafted, then saved by a person)
  updated_by   INTEGER,
  updated_at   TEXT NOT NULL
);
