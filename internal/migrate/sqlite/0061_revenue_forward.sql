-- 0061_revenue_forward.sql: for sellers whose Paystack webhook already goes to their own server.
-- Their handler, after its own check, sends the same event on to Clearlook with this key. The key
-- is good for one thing only: that site's forward address. Kept as a hash; shown once.
ALTER TABLE revenue_connections ADD COLUMN forward_hash TEXT;
