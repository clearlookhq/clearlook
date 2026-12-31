-- 0125 (SQLite): each app's own icon, uploaded by its owner and shown on the pages people see when
-- they tap or scan a link. Always a 256x256 PNG we drew ourselves from the upload.
ALTER TABLE link_apps ADD COLUMN icon BLOB;
ALTER TABLE link_apps ADD COLUMN icon_at TEXT;
