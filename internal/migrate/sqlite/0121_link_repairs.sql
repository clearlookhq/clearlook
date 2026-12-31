-- 0121 (SQLite): self-healing links (Deep Links PRD A6, DL-42). When the daily health check fails,
-- the cause is found and one fix proposed; a person applies it (or dismisses it) and can undo it.
CREATE TABLE link_repairs (
  id            TEXT PRIMARY KEY,         -- rep_…
  project_id    INTEGER NOT NULL,
  subject       TEXT NOT NULL,            -- app:<id> | link:<id>, as in link_health_checks
  check_id      TEXT NOT NULL,            -- the failed check: destination, route, apple_file, play_store…
  cause         TEXT NOT NULL,            -- cert_expired, page_missing, route_missing, store_removed, file_mismatch…
  state         TEXT NOT NULL,            -- proposed | applied | dismissed | undone | resolved
  title         TEXT NOT NULL,            -- what is wrong, in words
  diagnosis     TEXT NOT NULL,            -- why, in words
  evidence_json TEXT NOT NULL DEFAULT '[]',
  fix_kind      TEXT NOT NULL,            -- switch_page | switch_route | add_fallbacks | recheck | manual
  fix_title     TEXT NOT NULL,
  fix_detail    TEXT NOT NULL,
  fix_json      TEXT NOT NULL DEFAULT '{}',
  undo_json     TEXT,                     -- what apply changed, so undo puts it back
  back          INTEGER NOT NULL DEFAULT 0, -- a switched page answers again: offer to switch back
  created_at    TEXT NOT NULL,
  updated_at    TEXT NOT NULL,
  decided_at    TEXT,
  decided_by    INTEGER
);
CREATE INDEX link_repairs_project ON link_repairs (project_id, state, created_at);
CREATE UNIQUE INDEX link_repairs_open ON link_repairs (project_id, subject, check_id) WHERE state = 'proposed';
