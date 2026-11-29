-- 0003_identity.sql : mirrors of Postgres source-of-truth tables
CREATE TABLE IF NOT EXISTS device_user_links
(
    project_id   UInt64,
    environment  LowCardinality(String),
    device_id    String,
    user_id      String,
    linked_at    DateTime64(3, 'UTC'),   -- timestamp of the identify event that created the link
    source       Enum8('identify' = 0, 'alias_call' = 1, 'import' = 2, 'admin' = 3),
    version      UInt64,                 -- Postgres row version
    is_deleted   UInt8 DEFAULT 0
)
ENGINE = ReplacingMergeTree(version, is_deleted)
ORDER BY (project_id, environment, device_id, user_id);

CREATE TABLE IF NOT EXISTS user_aliases       -- explicit, reversible "link users" rows
(
    project_id     UInt64,
    environment    LowCardinality(String),
    from_user_id   String,
    to_user_id     String,                   -- already flattened to the canonical id by Postgres
    version        UInt64,
    is_deleted     UInt8 DEFAULT 0
)
ENGINE = ReplacingMergeTree(version, is_deleted)
ORDER BY (project_id, environment, from_user_id);

CREATE TABLE IF NOT EXISTS user_profiles
(
    project_id      UInt64,
    environment     LowCardinality(String),
    user_id         String,
    properties      JSON(max_dynamic_paths = 256),
    properties_null_keys Array(LowCardinality(String)),
    first_seen_at   DateTime64(3, 'UTC'),
    last_seen_at    DateTime64(3, 'UTC'),
    version         UInt64,
    is_deleted      UInt8 DEFAULT 0
)
ENGINE = ReplacingMergeTree(version, is_deleted)
ORDER BY (project_id, environment, user_id);

CREATE TABLE IF NOT EXISTS account_profiles
(
    project_id      UInt64,
    environment     LowCardinality(String),
    account_type    LowCardinality(String),  -- e.g. 'company', 'workspace'
    account_id      String,
    name            String,
    properties      JSON(max_dynamic_paths = 256),
    properties_null_keys Array(LowCardinality(String)),
    first_seen_at   DateTime64(3, 'UTC'),
    last_seen_at    DateTime64(3, 'UTC'),
    version         UInt64,
    is_deleted      UInt8 DEFAULT 0
)
ENGINE = ReplacingMergeTree(version, is_deleted)
ORDER BY (project_id, environment, account_type, account_id);
