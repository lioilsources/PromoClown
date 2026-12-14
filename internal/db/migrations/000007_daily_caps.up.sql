-- daily_cap counts posts per account and day on every platform alike. X bills
-- every post, Bluesky does not, so a project can cap one platform lower:
-- "x=3" lines, the same format as postiz_accounts. A platform left out uses
-- daily_cap.
ALTER TABLE projects ADD COLUMN daily_caps TEXT NOT NULL DEFAULT '';
