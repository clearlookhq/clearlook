-- 0016_heatmap_layouts.sql: a page's wireframe for heatmaps without a recording. Only boxes (where a
-- heading, text, button, image or field sits, and its size), never words or pictures; the newest per
-- page and layout is the one drawn.
CREATE TABLE IF NOT EXISTS heatmap_layouts (
  project_id UBIGINT NOT NULL,
  path       VARCHAR NOT NULL,
  bucket     VARCHAR NOT NULL,
  ts         TIMESTAMP NOT NULL,
  dw         INTEGER NOT NULL,
  dh         INTEGER NOT NULL,
  boxes      VARCHAR NOT NULL
);
