-- 0059_revenue.sql: revenue by source (Databuddy PRD, DB-2: RV-1, RV-7).

-- Where each visitor came from, kept when their events are long gone (raw events stay 30 days on
-- the free server): the first touch, and the last touch that wasn't a direct visit. A person's
-- touch is read across their devices (device_user_links), so a payment weeks later on another
-- device still credits the source that brought them.
CREATE TABLE visitor_touches (
  project_id     INTEGER NOT NULL,
  environment    TEXT NOT NULL,
  device_id      TEXT NOT NULL,
  first_at       TEXT NOT NULL,
  first_channel  TEXT NOT NULL DEFAULT '',
  first_referrer TEXT NOT NULL DEFAULT '',
  first_source   TEXT NOT NULL DEFAULT '', -- utm_source
  first_medium   TEXT NOT NULL DEFAULT '',
  first_campaign TEXT NOT NULL DEFAULT '',
  first_page     TEXT NOT NULL DEFAULT '',
  last_at        TEXT,                     -- the last non-direct touch (NULL: only direct so far)
  last_channel   TEXT NOT NULL DEFAULT '',
  last_referrer  TEXT NOT NULL DEFAULT '',
  last_source    TEXT NOT NULL DEFAULT '',
  last_medium    TEXT NOT NULL DEFAULT '',
  last_campaign  TEXT NOT NULL DEFAULT '',
  last_page      TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (project_id, environment, device_id)
);

-- One row per payment a provider reports (or the site sends). Idempotent on the provider's own id,
-- so a webhook sent twice counts once. No card data, no names: the customer is a salted hash,
-- kept only to match a payment to a person.
CREATE TABLE payments (
  id              INTEGER PRIMARY KEY,
  project_id      INTEGER NOT NULL,
  environment     TEXT NOT NULL DEFAULT 'production',
  provider        TEXT NOT NULL,            -- paystack | stripe | lemonsqueezy | paddle | polar | manual
  external_id     TEXT NOT NULL,
  amount_minor    INTEGER NOT NULL,         -- in the currency's smallest unit, as charged
  currency        TEXT NOT NULL,            -- ISO 4217, upper case
  refunded_minor  INTEGER NOT NULL DEFAULT 0,
  status          TEXT NOT NULL DEFAULT 'paid', -- paid | refunded | partially_refunded | failed
  kind            TEXT NOT NULL DEFAULT 'one_time', -- one_time | first_payment | renewal
  customer_hash   TEXT NOT NULL DEFAULT '', -- salted hash of the provider's customer id or email
  visitor_id      TEXT NOT NULL DEFAULT '', -- the device id the checkout carried (clearlook_vid)
  user_id         TEXT NOT NULL DEFAULT '', -- the site's user id, when identify() matched
  paid_at         TEXT NOT NULL,
  created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
  UNIQUE (project_id, provider, external_id)
);
CREATE INDEX payments_project_time ON payments (project_id, environment, paid_at);
CREATE INDEX payments_customer ON payments (project_id, customer_hash);

-- Daily exchange rates, for showing every payment in the project's display currency. Naira, cedi,
-- shilling and rand included. The page says which day's rates it used.
CREATE TABLE fx_rates (
  day      TEXT NOT NULL,    -- YYYY-MM-DD (UTC)
  currency TEXT NOT NULL,    -- ISO 4217
  per_usd  REAL NOT NULL,    -- units of this currency for one US dollar
  source   TEXT NOT NULL,
  PRIMARY KEY (day, currency)
);
