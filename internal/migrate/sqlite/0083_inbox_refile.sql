-- 0083_inbox_refile.sql
-- error alerts from before this rule: the small ones (a new issue that is not a crash, or any issue
-- outside production) move to General, as new ones now do (internal/errors Severity)
UPDATE alerts SET severity = 'info'
WHERE source = 'errors' AND severity = 'warning' AND dedup_key LIKE '%:new'
  AND (source_ref IN (SELECT id FROM issues WHERE level <> 'fatal')
       OR dedup_key NOT LIKE '%:production:new' AND dedup_key NOT LIKE '%::new');
