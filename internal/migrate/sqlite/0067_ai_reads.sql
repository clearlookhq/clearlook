-- 0067_ai_reads.sql: pages AI crawlers read (Databuddy PRD DD-1). Crawlers don't run the script, so
-- a site's server reports them (POST /v1/crawl); only daily counts per bot and path are kept,
-- never a raw log line, never an IP.
CREATE TABLE ai_reads (
  project_id INTEGER NOT NULL,
  day        TEXT NOT NULL,      -- YYYY-MM-DD (UTC)
  bot        TEXT NOT NULL,      -- GPTBot, ClaudeBot, PerplexityBot…
  path       TEXT NOT NULL,
  reads      INTEGER NOT NULL DEFAULT 0,
  last_at    TEXT NOT NULL,
  PRIMARY KEY (project_id, day, bot, path)
);
