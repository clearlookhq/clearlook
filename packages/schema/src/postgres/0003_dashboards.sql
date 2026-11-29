-- 0003_dashboards.sql : saved insights and dashboards (PRD 10.11).
-- An insight stores the question (the view's settings), never SQL, so the query layer can
-- change under it. A dashboard's tiles live in `layout` as an ordered list:
--   { id, type: 'insight' | 'text' | 'heading', insight_id?, text?, w: 1..3 (thirds), preset? }
-- Deleting is soft, so a tile can say who removed its insight and when.
ALTER TABLE insights   ADD COLUMN IF NOT EXISTS kind        text NOT NULL DEFAULT 'trends';
ALTER TABLE insights   ADD COLUMN IF NOT EXISTS description text NOT NULL DEFAULT '';
ALTER TABLE insights   ADD COLUMN IF NOT EXISTS deleted_by  text;
ALTER TABLE dashboards ADD COLUMN IF NOT EXISTS description text NOT NULL DEFAULT '';
ALTER TABLE dashboards ADD COLUMN IF NOT EXISTS tags        text[] NOT NULL DEFAULT '{}';
ALTER TABLE dashboards ADD COLUMN IF NOT EXISTS certified   boolean NOT NULL DEFAULT false;
ALTER TABLE dashboards ADD COLUMN IF NOT EXISTS owner_name  text;
ALTER TABLE dashboards ADD COLUMN IF NOT EXISTS template    text;
CREATE INDEX IF NOT EXISTS insights_project   ON insights (project_id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS dashboards_project ON dashboards (project_id) WHERE deleted_at IS NULL;
