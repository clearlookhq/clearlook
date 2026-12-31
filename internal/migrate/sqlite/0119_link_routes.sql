-- 0119 (SQLite): each app's route map, read from its code; links to screens it doesn't have are
-- stopped (Deep Links PRD DL-36).
CREATE TABLE link_routes (
  app_id      TEXT PRIMARY KEY,
  project_id  INTEGER NOT NULL,
  source      TEXT NOT NULL,     -- go_router | auto_route | react_navigation | expo_router | android | ios | manual
  routes_json TEXT NOT NULL,     -- [{"path":"/product/:id","prefix":false,"file":"lib/router.dart:12"}]
  updated_at  TEXT NOT NULL,
  updated_by  INTEGER
);
