-- Admins can delete the selfie of a decided verification request (biometric
-- data, UU PDP). The request stays as the audit trail; the selfie is gone.
ALTER TABLE verification_requests ALTER COLUMN selfie_media_id DROP NOT NULL;
ALTER TABLE verification_requests
    ADD COLUMN selfie_deleted_at TIMESTAMPTZ,
    ADD COLUMN selfie_deleted_by UUID REFERENCES admins(id) ON DELETE SET NULL;
