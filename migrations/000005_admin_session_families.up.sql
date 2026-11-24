-- A refresh token rotates on every use, so one signed-in browser is a chain of
-- admin_sessions rows. family_id ties the chain together (it is the session id
-- the dashboard shows and revokes); ended_at marks a chain that was signed out
-- or revoked, as opposed to a row that was merely rotated (revoked_at).
ALTER TABLE admin_sessions
    ADD COLUMN family_id UUID,
    ADD COLUMN signed_in_at TIMESTAMP WITH TIME ZONE,
    ADD COLUMN ended_at TIMESTAMP WITH TIME ZONE;

UPDATE admin_sessions SET family_id = id, signed_in_at = COALESCE(created_at, NOW());
-- Existing chains cannot be told apart, so end the ones already revoked.
UPDATE admin_sessions SET ended_at = revoked_at WHERE revoked_at IS NOT NULL;

ALTER TABLE admin_sessions
    ALTER COLUMN family_id SET NOT NULL,
    ALTER COLUMN signed_in_at SET NOT NULL;

CREATE INDEX idx_admin_sessions_family_id ON admin_sessions(family_id);
