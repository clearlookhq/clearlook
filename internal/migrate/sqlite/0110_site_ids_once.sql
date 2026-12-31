-- A removed site's number is never given to another site. Its events, recordings and files leave by
-- that number, now and again a day later, so a new site with the same number would lose its own.
-- (SQLite hands out the highest number plus one, which after a removal can be the one just freed.)
CREATE TRIGGER projects_id_once AFTER INSERT ON projects
WHEN EXISTS (SELECT 1 FROM purge_queue WHERE project_id = NEW.id)
BEGIN SELECT RAISE(ABORT, 'this site number was used before'); END;
