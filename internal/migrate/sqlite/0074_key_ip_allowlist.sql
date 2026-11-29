-- 0074_key_ip_allowlist.sql: a write key may accept events only from listed addresses (Databuddy
-- parity, security settings): IPs or CIDR ranges, a JSON list; NULL accepts any. For keys used
-- from a server; browser keys use allowed_origins instead.
ALTER TABLE api_keys ADD COLUMN allowed_ips TEXT;
