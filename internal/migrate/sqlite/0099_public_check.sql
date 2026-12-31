-- 0099_public_check.sql: the public check (Diagnosis PRD, phase 2): a website looked at from outside
-- by someone with no account. One row per domain, holding its last report. Who asked is never kept.
CREATE TABLE public_checks (
  host       TEXT PRIMARY KEY,            -- as typed, without www.
  final_host TEXT NOT NULL DEFAULT '',    -- where it led, without www.
  first_at   TEXT NOT NULL,
  ran_at     TEXT NOT NULL DEFAULT '',
  state      TEXT NOT NULL DEFAULT '',    -- the verdict's state
  runs       INTEGER NOT NULL DEFAULT 0,
  report     TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(report)),
  hidden     TEXT NOT NULL DEFAULT ''     -- '' | owner | operator
);
CREATE INDEX public_checks_ran ON public_checks (ran_at);
-- Google's phone test and the domain's age, kept so a second check doesn't ask again
CREATE TABLE public_check_cache (
  key  TEXT PRIMARY KEY,                  -- <host>|psi:<path> | <host>|shot:<path> | <host>|registered
  body TEXT NOT NULL,
  at   TEXT NOT NULL
);
