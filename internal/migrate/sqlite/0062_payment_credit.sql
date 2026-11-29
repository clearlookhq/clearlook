-- 0062_payment_credit.sql: both credit answers saved on each payment (revenue PRD 5.2), so switching
-- between "found you" (first touch) and "closed the sale" (last touch) is instant and old reports
-- never change. Renewals inherit the first payment's credit. status 'seen' is a payment the page
-- saw but the provider hasn't confirmed: never counted in confirmed totals.
ALTER TABLE payments ADD COLUMN first_source   TEXT NOT NULL DEFAULT '';
ALTER TABLE payments ADD COLUMN first_campaign TEXT NOT NULL DEFAULT '';
ALTER TABLE payments ADD COLUMN first_page     TEXT NOT NULL DEFAULT '';
ALTER TABLE payments ADD COLUMN first_at       TEXT NOT NULL DEFAULT '';
ALTER TABLE payments ADD COLUMN last_source    TEXT NOT NULL DEFAULT '';
ALTER TABLE payments ADD COLUMN last_campaign  TEXT NOT NULL DEFAULT '';
ALTER TABLE payments ADD COLUMN last_page      TEXT NOT NULL DEFAULT '';
ALTER TABLE payments ADD COLUMN last_at        TEXT NOT NULL DEFAULT '';
ALTER TABLE payments ADD COLUMN credited_at    TEXT;
