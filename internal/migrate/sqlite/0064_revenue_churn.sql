-- 0064_revenue_churn.sql: customers who stopped paying (revenue PRD 7, RS-11): a cancelled
-- subscription or a failed renewal, from the provider's own signed events. Credited, like
-- renewals, to the source of the customer's first payment.
CREATE TABLE revenue_churn (
  project_id    INTEGER NOT NULL,
  environment   TEXT NOT NULL DEFAULT 'production',
  provider      TEXT NOT NULL,
  subscription  TEXT NOT NULL,             -- the provider's subscription code, or the customer's
  customer_hash TEXT NOT NULL DEFAULT '',
  kind          TEXT NOT NULL,             -- cancelled | failed
  at            TEXT NOT NULL,
  PRIMARY KEY (project_id, provider, subscription, kind)
);
CREATE INDEX revenue_churn_time ON revenue_churn (project_id, environment, at);
