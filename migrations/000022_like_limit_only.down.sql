DELETE FROM app_configs WHERE key = 'like_limit_window_minutes';
INSERT INTO app_configs (id, created_at, updated_at, key, value)
VALUES (gen_random_uuid(), now(), now(), 'max_free_swipes_per_day', '10'::jsonb)
ON CONFLICT (key) DO NOTHING;

ALTER TABLE users ADD COLUMN IF NOT EXISTS swipe_count_today INT DEFAULT 0, ADD COLUMN IF NOT EXISTS swipe_count_date DATE;
