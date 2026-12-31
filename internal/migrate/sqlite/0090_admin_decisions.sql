-- 0090_admin_decisions.sql: the decision log on /admin (admin spec AD-10). One decision per weekly
-- review, with the number it rests on, so a number that never changes a decision can be dropped.
CREATE TABLE admin_decisions (
  id         INTEGER PRIMARY KEY,
  date       TEXT NOT NULL,
  metric     TEXT NOT NULL,
  decision   TEXT NOT NULL,
  made_by    INTEGER,
  created_at TEXT NOT NULL
);
