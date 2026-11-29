-- 0006_profile.sql : what people tell us in onboarding (what describes them, what they want
-- to learn), kept to suggest templates and tours. Nothing here is required.
ALTER TABLE users ADD COLUMN IF NOT EXISTS profile jsonb NOT NULL DEFAULT '{}';
