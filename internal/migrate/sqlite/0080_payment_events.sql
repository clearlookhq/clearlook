-- A confirmed payment with a known visitor becomes one $payment event in the event store, so a
-- funnel can end in a payment (Databuddy PRD RV-6). event_at marks it written, so a webhook sent
-- twice, or a visitor learned later, still writes it once.
ALTER TABLE payments ADD COLUMN event_at TEXT;
