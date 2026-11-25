DROP INDEX IF EXISTS idx_user_reports_target_user_ids;
-- Reports whose target no longer exists cannot point back to it.
DELETE FROM user_reports WHERE reported_entity_id NOT IN (SELECT id FROM entities);
ALTER TABLE user_reports
    DROP COLUMN target_user_ids,
    DROP COLUMN target_name,
    DROP COLUMN target_type;
ALTER TABLE user_reports ADD CONSTRAINT user_reports_reported_entity_id_fkey
    FOREIGN KEY (reported_entity_id) REFERENCES entities(id) ON DELETE CASCADE;
