-- 0116 (SQLite): the referral kit and link webhooks (Deep Links PRD DL-21, DL-22).
-- An invite link belongs to one of the app's users (the app's own id, never an email or phone).
-- A referral is one person who opened an invite link and signed up; it qualifies once, when the
-- app or the app's server says the rewarded action happened. Nothing about the phone is matched.
CREATE TABLE link_invites (
  link_id          TEXT PRIMARY KEY,
  project_id       INTEGER NOT NULL REFERENCES projects(id),
  referrer_user_id TEXT NOT NULL,
  destination      TEXT NOT NULL,
  created_at       TEXT NOT NULL
);
CREATE UNIQUE INDEX link_invites_user ON link_invites(project_id, referrer_user_id, destination);

CREATE TABLE referrals (
  id                TEXT PRIMARY KEY,
  project_id        INTEGER NOT NULL REFERENCES projects(id),
  link_id           TEXT NOT NULL,
  referrer_user_id  TEXT NOT NULL,
  invitee_user_id   TEXT NOT NULL,
  click_id          TEXT NOT NULL DEFAULT '',
  joined_at         TEXT NOT NULL,
  qualified_event   TEXT,
  qualified_at      TEXT,
  qualified_by      TEXT,                   -- app | server
  reward_status     TEXT NOT NULL DEFAULT 'pending' -- pending | qualified | rewarded | rejected
);
-- one referral per invitee, and per tap on an invite link: one tap can't sign up many accounts
-- (nothing lasting about the phone is kept or sent)
CREATE UNIQUE INDEX referrals_invitee ON referrals(project_id, invitee_user_id);
CREATE UNIQUE INDEX referrals_click ON referrals(project_id, click_id) WHERE click_id <> '';
CREATE INDEX referrals_referrer ON referrals(project_id, referrer_user_id);

CREATE TABLE link_webhooks (
  id          TEXT PRIMARY KEY,
  project_id  INTEGER NOT NULL REFERENCES projects(id),
  url         TEXT NOT NULL,
  events      TEXT NOT NULL,              -- JSON list
  secret      BLOB NOT NULL,              -- the signing secret, sealed
  created_at  TEXT NOT NULL,
  last_status TEXT,                       -- delivered | failed
  last_at     TEXT,
  deleted_at  TEXT
);
CREATE INDEX link_webhooks_project ON link_webhooks(project_id) WHERE deleted_at IS NULL;

CREATE TABLE link_webhook_deliveries (
  id          TEXT PRIMARY KEY,           -- msg_…, the webhook-id header; the same on every retry
  webhook_id  TEXT NOT NULL,
  project_id  INTEGER NOT NULL,
  event       TEXT NOT NULL,
  body        TEXT NOT NULL,
  status      TEXT NOT NULL DEFAULT 'pending', -- pending | delivered | failed
  attempts    INTEGER NOT NULL DEFAULT 0,
  next_at     TEXT NOT NULL,
  last_code   INTEGER,
  last_error  TEXT,
  created_at  TEXT NOT NULL,
  delivered_at TEXT
);
CREATE INDEX link_webhook_due ON link_webhook_deliveries(status, next_at);
CREATE INDEX link_webhook_log ON link_webhook_deliveries(webhook_id, created_at);
