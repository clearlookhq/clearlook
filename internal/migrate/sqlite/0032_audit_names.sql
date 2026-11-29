-- 0032_audit_names.sql: the Product overview template's first tile showed the 30-day total under
-- "Daily visitors"; it is called "Visitors" now, on dashboards already made from it too.
UPDATE insights SET name = 'Visitors' WHERE name = 'Daily visitors' AND kind = 'trends';

-- harmless browser warnings no longer alert (the Errors page already hid them); close the ones
-- that did
UPDATE alerts SET status = 'resolved', resolved_at = strftime('%Y-%m-%dT%H:%M:%fZ','now'), resolve_reason = 'Harmless browser warning'
WHERE source = 'errors' AND status <> 'resolved'
  AND (title LIKE '%ResizeObserver loop completed with undelivered notifications%' OR title LIKE '%ResizeObserver loop limit exceeded%');
