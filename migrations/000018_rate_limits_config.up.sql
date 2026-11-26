-- Rate limit overrides, edited from the admin dashboard. Empty: every limit
-- keeps the default written next to its route.
INSERT INTO app_configs (id, created_at, updated_at, key, value, description)
VALUES (gen_random_uuid(), now(), now(), 'rate_limits', '{}'::jsonb,
        'Rate limit overrides by scope: {"scope": {"max": 30, "window_seconds": 60}}')
ON CONFLICT (key) DO NOTHING;
