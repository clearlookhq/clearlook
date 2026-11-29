-- 0007_erasure.sql : the erasure ledger (PRD 7.6, 18). One row per request, never deleted: who
-- asked, about whom, which ids that resolved to (frozen at request time), and how far it got.
--   received -> hidden (lightweight deletes, every minute) -> purged (nightly, one mutation per
--   table) -> verified (rows counted per store, certificate). The ledger is replayed at start-up
--   so a restored backup never brings an erased person back.
CREATE TABLE IF NOT EXISTS deletion_requests (
  id            bigserial PRIMARY KEY,
  project_id    bigint NOT NULL REFERENCES projects(id),
  environment   text NOT NULL DEFAULT 'production',
  subject_kind  text NOT NULL CHECK (subject_kind IN ('user_id','device_id','email')),
  subject       text NOT NULL,
  target        jsonb NOT NULL DEFAULT '{}',
  block_future  boolean NOT NULL DEFAULT false,
  status        text NOT NULL DEFAULT 'received' CHECK (status IN ('received','hidden','purged','verified','failed')),
  counts        jsonb NOT NULL DEFAULT '{}',
  error         text,
  requested_by  bigint REFERENCES users(id),
  requested_by_name text,
  created_at    timestamptz NOT NULL DEFAULT now(),
  hidden_at     timestamptz,
  purged_at     timestamptz,
  verified_at   timestamptz
);
CREATE INDEX IF NOT EXISTS deletion_requests_project ON deletion_requests (project_id, created_at DESC);
CREATE INDEX IF NOT EXISTS deletion_requests_open ON deletion_requests (status) WHERE status IN ('received','hidden','purged');
