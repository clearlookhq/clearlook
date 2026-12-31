-- Deep Links DL-43: the weekly links summary, on unless a project turns it off
ALTER TABLE projects ADD COLUMN links_weekly INTEGER NOT NULL DEFAULT 1;
