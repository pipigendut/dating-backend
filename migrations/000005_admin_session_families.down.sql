DROP INDEX IF EXISTS idx_admin_sessions_family_id;
ALTER TABLE admin_sessions
    DROP COLUMN IF EXISTS ended_at,
    DROP COLUMN IF EXISTS signed_in_at,
    DROP COLUMN IF EXISTS family_id;
