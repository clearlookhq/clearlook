-- 0004_subscriptions.sql : scheduled reports (PRD 10.11). A dashboard or an insight is sent
-- daily, weekly or monthly at an hour in the project timezone, to email addresses or a Slack
-- incoming webhook. next_run_at is the next send; failures retry 3 times, then last_error is
-- kept for the owner to see.
CREATE TABLE IF NOT EXISTS subscriptions (
  id            bigserial PRIMARY KEY,
  project_id    bigint NOT NULL REFERENCES projects(id),
  target_type   text NOT NULL CHECK (target_type IN ('dashboard','insight')),
  target_id     bigint NOT NULL,
  frequency     text NOT NULL CHECK (frequency IN ('daily','weekly','monthly')),
  hour          int NOT NULL CHECK (hour BETWEEN 0 AND 23),
  weekday       int NOT NULL DEFAULT 1 CHECK (weekday BETWEEN 1 AND 7),
  day_of_month  int NOT NULL DEFAULT 1 CHECK (day_of_month BETWEEN 1 AND 28),
  channel       text NOT NULL CHECK (channel IN ('email','slack')),
  recipients    text[] NOT NULL DEFAULT '{}',
  webhook_url   text,
  next_run_at   timestamptz NOT NULL,
  last_sent_at  timestamptz,
  last_error    text,
  failures      int NOT NULL DEFAULT 0,
  owner_name    text,
  deleted_at    timestamptz,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS subscriptions_due ON subscriptions (next_run_at) WHERE deleted_at IS NULL;
