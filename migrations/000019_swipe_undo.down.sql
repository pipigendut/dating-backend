ALTER TABLE swipes
    DROP COLUMN IF EXISTS cleared_like_at,
    DROP COLUMN IF EXISTS cleared_like_direction;
