-- 0065_payment_survey.sql: "How did you hear about us?" right after paying (revenue PRD 6, RS-10).
-- One answer per payment; only the answer is kept (and its group), never anything else about the
-- buyer. Answers sit beside the tracked source; they never overwrite it.
CREATE TABLE survey_answers (
  project_id  INTEGER NOT NULL,
  environment TEXT NOT NULL DEFAULT 'production',
  provider    TEXT NOT NULL,
  reference   TEXT NOT NULL,
  device_id   TEXT NOT NULL DEFAULT '',
  answer      TEXT NOT NULL,
  grp         TEXT NOT NULL,
  at          TEXT NOT NULL,
  PRIMARY KEY (project_id, provider, reference)
);
