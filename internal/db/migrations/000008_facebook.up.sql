-- The platform CHECK listed the platforms by name and SQLite cannot alter a
-- CHECK. Replacing the column drops it without rebuilding posts, which
-- post_events and tributes reference. core validates against model.Platforms.
DROP INDEX posts_platform_scheduled;
DROP INDEX posts_account_scheduled;
ALTER TABLE posts ADD COLUMN platform_new TEXT NOT NULL DEFAULT '';
UPDATE posts SET platform_new = platform;
ALTER TABLE posts DROP COLUMN platform;
ALTER TABLE posts RENAME COLUMN platform_new TO platform;
CREATE INDEX posts_platform_scheduled ON posts (platform, scheduled_at);
CREATE INDEX posts_account_scheduled ON posts (platform, account, scheduled_at);
