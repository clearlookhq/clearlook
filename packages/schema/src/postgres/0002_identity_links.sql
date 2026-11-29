-- 0002_identity_links.sql : admin "link users" (PRD 10.9). Reversible: unlinking sets
-- deleted_at; ClickHouse mirrors each change into user_aliases. Two user ids are never
-- merged implicitly.
CREATE TABLE IF NOT EXISTS user_aliases (
  id            bigserial PRIMARY KEY,
  project_id    bigint NOT NULL,
  environment   text NOT NULL,
  from_user_id  text NOT NULL,
  to_user_id    text NOT NULL,
  created_by    text NOT NULL DEFAULT 'admin',
  created_at    timestamptz NOT NULL DEFAULT now(),
  deleted_at    timestamptz,
  CHECK (from_user_id <> to_user_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS user_aliases_live ON user_aliases (project_id, environment, from_user_id) WHERE deleted_at IS NULL;
