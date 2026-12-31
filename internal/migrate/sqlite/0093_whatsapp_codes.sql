-- 0093_whatsapp_codes.sql (SQLite): WhatsApp source codes (see who visits, phase 3). One number and
-- message per project; one short link per place it is posted, opening wa.me with the message and a
-- code like "(ref IG1)", so a chat can be traced to the post. The owner marks chats they answered;
-- sales go to revenue as manual sales with the link's campaign, so money follows the code.
CREATE TABLE whatsapp_setup (
  project_id  INTEGER PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
  number      TEXT NOT NULL,                       -- digits with country code, no +
  message     TEXT NOT NULL DEFAULT '',
  updated_at  TEXT NOT NULL
);
CREATE TABLE whatsapp_codes (
  link_id     TEXT PRIMARY KEY REFERENCES links(id) ON DELETE CASCADE,
  project_id  INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  code        TEXT NOT NULL,                       -- IG1, FL2 … upper case, unique per project
  place       TEXT NOT NULL,                       -- Instagram bio, Flyer …
  source      TEXT NOT NULL,                       -- the source revenue credits: Instagram, Print …
  created_at  TEXT NOT NULL,
  UNIQUE (project_id, code)
);
CREATE TABLE whatsapp_chats (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  project_id  INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  link_id     TEXT NOT NULL REFERENCES links(id) ON DELETE CASCADE,
  at          TEXT NOT NULL
);
CREATE INDEX whatsapp_chats_link ON whatsapp_chats (project_id, link_id, at);
