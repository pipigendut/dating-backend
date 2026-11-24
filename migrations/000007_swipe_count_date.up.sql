-- The day swipe_count_today belongs to. The counter used to be reset by
-- comparing last_active_at with today, but last_active_at is now also set on
-- sign-in and token refresh, so it no longer marks the last swipe.
ALTER TABLE users ADD COLUMN swipe_count_date DATE;
UPDATE users SET swipe_count_date = last_active_at::date WHERE last_active_at IS NOT NULL;
