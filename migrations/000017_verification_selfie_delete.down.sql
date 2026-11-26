ALTER TABLE verification_requests
    DROP COLUMN IF EXISTS selfie_deleted_by,
    DROP COLUMN IF EXISTS selfie_deleted_at;
-- Requests whose selfie was deleted have none to point to, so the column can
-- only be made required again when there are none.
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM verification_requests WHERE selfie_media_id IS NULL) THEN
        ALTER TABLE verification_requests ALTER COLUMN selfie_media_id SET NOT NULL;
    END IF;
END $$;
