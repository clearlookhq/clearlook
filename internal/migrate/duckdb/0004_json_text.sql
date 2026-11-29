-- 0004_json_text.sql: the Appender wrote properties and account_ids into JSON columns as one quoted
-- string, so lookups by key found nothing. Keep them as text holding the JSON object (DuckDB's JSON
-- functions read text the same way) and unwrap the rows already stored.
ALTER TABLE events ALTER COLUMN properties SET DATA TYPE VARCHAR USING CASE WHEN json_type(properties) = 'VARCHAR' THEN json_extract_string(properties, '$') ELSE CAST(properties AS VARCHAR) END;
ALTER TABLE events ALTER COLUMN account_ids SET DATA TYPE VARCHAR USING CASE WHEN json_type(account_ids) = 'VARCHAR' THEN json_extract_string(account_ids, '$') ELSE CAST(account_ids AS VARCHAR) END;
