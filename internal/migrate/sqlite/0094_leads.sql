-- 0094_leads.sql (SQLite): consented leads (see who visits, phase 3). A form the owner marks with
-- data-clearlook-lead sends what the visitor typed and chose to send, here and nowhere else (never
-- into events). A $lead event with the same reference ties the lead to its visit, so the owner sees
-- the source and the pages read. Deleted on request, one lead or every lead from an email.
CREATE TABLE leads (
  id          TEXT PRIMARY KEY,
  project_id  INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  reference   TEXT NOT NULL,                       -- ld_… from the page, joins the $lead event
  form        TEXT NOT NULL DEFAULT '',            -- the form's id, name or action
  page        TEXT NOT NULL DEFAULT '',            -- the page path it was sent from
  fields      TEXT NOT NULL DEFAULT '[]',          -- [{"name": "Email", "value": "…"}], in form order
  email       TEXT NOT NULL DEFAULT '',            -- lower case, for deletion requests
  name        TEXT NOT NULL DEFAULT '',
  device_id   TEXT NOT NULL DEFAULT '',
  session_id  TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL,
  UNIQUE (project_id, reference)
);
CREATE INDEX leads_project ON leads (project_id, created_at);
CREATE INDEX leads_email ON leads (project_id, email);
