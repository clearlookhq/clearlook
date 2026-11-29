-- 0033_shared.sql: the shared free instance (PRD 34.4, 34.5): email codes for signing up and signing
-- in, the waitlist when sign-ups pause, and the daily email budget.

-- one live code per email; a new code replaces the old one
CREATE TABLE email_codes (
  email      TEXT COLLATE NOCASE PRIMARY KEY,
  purpose    TEXT NOT NULL CHECK (purpose IN ('signup','signin')),
  name       TEXT,
  code_hash  BLOB NOT NULL,              -- sha256 of email|code
  tries      INTEGER NOT NULL DEFAULT 0, -- wrong guesses; 5 spends the code
  timezone   TEXT,
  language   TEXT,
  expires_at TEXT NOT NULL,
  created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

-- every code sent, for the per-email and per-address limits (3 an hour per email, 20 a day per address)
CREATE TABLE code_sends (
  email TEXT COLLATE NOCASE NOT NULL,
  ip    TEXT NOT NULL,
  at    TEXT NOT NULL
);
CREATE INDEX code_sends_email ON code_sends (email, at);
CREATE INDEX code_sends_ip ON code_sends (ip, at);

-- people waiting while sign-ups are paused, served in order; an invite holds a place for 72 hours
CREATE TABLE waitlist (
  id         INTEGER PRIMARY KEY,
  email      TEXT COLLATE NOCASE UNIQUE NOT NULL,
  name       TEXT,
  timezone   TEXT,
  invited_at TEXT,
  slot_until TEXT,
  joined_at  TEXT,
  created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

-- emails sent per UTC day and kind (signup, signin, alert, waitlist)
CREATE TABLE email_budget (
  day  TEXT NOT NULL,
  kind TEXT NOT NULL,
  sent INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (day, kind)
);

-- small instance-wide switches the operator flips (signups_paused)
CREATE TABLE instance_state (
  key        TEXT PRIMARY KEY,
  value      TEXT NOT NULL,
  updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
