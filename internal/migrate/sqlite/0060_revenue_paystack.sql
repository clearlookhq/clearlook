-- 0060_revenue_paystack.sql: connecting a payment provider without its secret key (DB-3, RV-2).

-- One per site, provider and mode. The provider posts to /v1/revenue/<provider>/<token>; the token
-- only says which site, the signing secret (sealed) proves the message came from the provider.
-- Paystack's webhook signing secret (whsec_…) checks signatures only: it can't read balances or
-- move money, unlike the API secret key, which Clearlook never asks for.
CREATE TABLE revenue_connections (
  id             INTEGER PRIMARY KEY,
  project_id     INTEGER NOT NULL,
  provider       TEXT NOT NULL,                 -- paystack
  mode           TEXT NOT NULL,                 -- test | live
  token          TEXT NOT NULL UNIQUE,          -- in the webhook address
  secret_sealed  BLOB,                          -- the signing secret, sealed with the instance key
  created_by     INTEGER,
  created_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  last_event_at  TEXT,
  last_error     TEXT,
  UNIQUE (project_id, provider, mode)
);

-- A payment the browser saw succeed: its reference and the visitor who paid. The amount never comes
-- from here; it comes from the provider's signed webhook, matched on the reference.
CREATE TABLE payment_refs (
  project_id  INTEGER NOT NULL,
  environment TEXT NOT NULL DEFAULT 'production',
  provider    TEXT NOT NULL,
  reference   TEXT NOT NULL,
  device_id   TEXT NOT NULL DEFAULT '',
  user_id     TEXT NOT NULL DEFAULT '',
  seen_at     TEXT NOT NULL,
  PRIMARY KEY (project_id, provider, reference)
);
