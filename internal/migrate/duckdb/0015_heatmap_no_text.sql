-- 0015_heatmap_no_text.sql: clicks no longer keep a button's visible words (they can hold a person's
-- name or pay details); only a label the site chose. Words already stored are wiped.
UPDATE heatmap_events SET click_text = '' WHERE coalesce(click_text, '') <> '';
