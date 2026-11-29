-- Heatmaps (PRD 11.10): one row per click, one per page view for scroll depth; no identifier.
-- x is a share of the page width, y is in page pixels; cx and cy are relative to a scrolling box.
CREATE TABLE heatmap_events (
  project_id UBIGINT   NOT NULL,
  ts         TIMESTAMP NOT NULL,
  path       VARCHAR   NOT NULL,
  bucket     VARCHAR   NOT NULL, -- mobile, tablet, desktop
  vw         INTEGER   NOT NULL,
  doc_h      INTEGER   NOT NULL DEFAULT 0,
  kind       VARCHAR   NOT NULL, -- click or scroll
  x          DOUBLE    NOT NULL DEFAULT 0,
  y          INTEGER   NOT NULL DEFAULT 0,
  selector   VARCHAR   NOT NULL DEFAULT '',
  layer      VARCHAR   NOT NULL DEFAULT '',
  container  VARCHAR   NOT NULL DEFAULT '',
  cx         INTEGER   NOT NULL DEFAULT 0,
  cy         INTEGER   NOT NULL DEFAULT 0,
  depth      DOUBLE    NOT NULL DEFAULT 0
);
