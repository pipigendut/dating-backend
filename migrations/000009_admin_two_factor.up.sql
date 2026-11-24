-- Two-factor authentication (TOTP) for admins. It is mandatory: an admin
-- without it is asked to set it up on their next sign-in.
ALTER TABLE admins
    ADD COLUMN totp_secret TEXT,                        -- encrypted with ADMIN_TOTP_KEY
    ADD COLUMN totp_enabled_at TIMESTAMP WITH TIME ZONE, -- NULL while not (yet) set up
    ADD COLUMN totp_last_step BIGINT;                   -- last code used, against replay

-- Single-use codes for when the authenticator is lost. Only hashes are kept.
CREATE TABLE admin_recovery_codes (
    id UUID PRIMARY KEY,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    admin_id UUID NOT NULL REFERENCES admins(id) ON DELETE CASCADE,
    code_hash TEXT NOT NULL,
    used_at TIMESTAMP WITH TIME ZONE
);
CREATE INDEX idx_admin_recovery_codes_admin_id ON admin_recovery_codes(admin_id);

-- Everyone signs in again, this time with two-factor authentication.
UPDATE admin_sessions
SET ended_at = NOW(), revoked_at = COALESCE(revoked_at, NOW())
WHERE ended_at IS NULL;
