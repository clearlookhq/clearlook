-- 0095_company_view.sql: the company view ("See who visits" phase 3). Off by default for every
-- site. With it on, each event gets the name of the organisation that owns the visitor's network
-- ($org), never the IP. Visitors in the EU, EEA, UK and Switzerland stay out unless company_view_eu
-- is on as well.
ALTER TABLE projects ADD COLUMN company_view INTEGER NOT NULL DEFAULT 0;
ALTER TABLE projects ADD COLUMN company_view_eu INTEGER NOT NULL DEFAULT 0;
