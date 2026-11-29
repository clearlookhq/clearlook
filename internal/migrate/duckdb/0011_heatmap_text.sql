-- 0011_heatmap_text.sql: the visible text of a clicked button or link (at most 60 characters),
-- so hotspots read "Get started" instead of a CSS selector. Never taken from form fields.
ALTER TABLE heatmap_events ADD COLUMN click_text VARCHAR DEFAULT '';
