-- 0106_public_check_counts.sql: how the public check is used, as daily totals (admin, Website checks).
-- A total is never tied to a website or a person: a country's row doesn't say what was checked from it.
CREATE TABLE public_check_counts (
  day  TEXT NOT NULL,              -- UTC, 2026-12-14
  what TEXT NOT NULL,              -- opened | asked | finished | state | asked_country ... (tally.go)
  key  TEXT NOT NULL DEFAULT '',   -- which country, source, verdict
  n    INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (day, what, key)
) WITHOUT ROWID;
-- what the kept reports can say about the days before this. Where those checks came from was never kept
INSERT INTO public_check_counts (day, what, key, n) SELECT substr(first_at, 1, 10), 'new', '', count(*) FROM public_checks WHERE runs > 0 AND first_at <> '' GROUP BY 1;
INSERT INTO public_check_counts (day, what, key, n) SELECT substr(ran_at, 1, 10), 'finished', '', sum(runs) FROM public_checks WHERE runs > 0 AND ran_at <> '' GROUP BY 1;
INSERT INTO public_check_counts (day, what, key, n) SELECT substr(ran_at, 1, 10), 'state', state, count(*) FROM public_checks WHERE runs > 0 AND ran_at <> '' AND state <> '' GROUP BY 1, 3;
INSERT INTO public_check_counts (day, what, key, n) SELECT substr(ran_at, 1, 10), 'site_kind', CASE WHEN json_extract(report, '$.goal.sure') THEN json_extract(report, '$.goal.kind') ELSE 'unsure' END, count(*)
  FROM public_checks WHERE runs > 0 AND ran_at <> '' AND json_extract(report, '$.goal.kind') IS NOT NULL GROUP BY 1, 3;
INSERT INTO public_check_counts (day, what, key, n) SELECT substr(ran_at, 1, 10), 'platform', json_extract(report, '$.platform_name'), count(*)
  FROM public_checks WHERE runs > 0 AND ran_at <> '' AND coalesce(json_extract(report, '$.platform_name'), '') <> '' GROUP BY 1, 3;
INSERT INTO public_check_counts (day, what, key, n) SELECT substr(ran_at, 1, 10), 'finding', json_extract(i.value, '$.id'), count(DISTINCT host)
  FROM public_checks, json_each(report, '$.issues') i WHERE runs > 0 AND ran_at <> '' AND json_extract(i.value, '$.id') IS NOT NULL GROUP BY 1, 3;
