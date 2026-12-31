-- 0087_admin_costs.sql: what running Clearlook costs, entered by month (admin spec AD-6). Credits
-- (cloud credits that paid a bill) are their own line, so a free month never looks like profit.
CREATE TABLE admin_costs (
  month      TEXT NOT NULL,            -- YYYY-MM
  line       TEXT NOT NULL,            -- server | storage | email | domain | payment_fees | credits
  amount_usd REAL NOT NULL,
  note       TEXT NOT NULL DEFAULT '',
  updated_by INTEGER,
  updated_at TEXT NOT NULL,
  PRIMARY KEY (month, line)
);
