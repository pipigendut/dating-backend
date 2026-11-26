-- Only likes are limited now, over a configurable window; swipes are not.
ALTER TABLE users DROP COLUMN IF EXISTS swipe_count_today, DROP COLUMN IF EXISTS swipe_count_date;

DELETE FROM app_configs WHERE key = 'max_free_swipes_per_day';
INSERT INTO app_configs (id, created_at, updated_at, key, value)
VALUES (gen_random_uuid(), now(), now(), 'like_limit_window_minutes', '1440'::jsonb)
ON CONFLICT (key) DO NOTHING;
