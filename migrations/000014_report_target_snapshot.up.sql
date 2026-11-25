-- A report must outlive what it is about. Disbanding a group (or deleting
-- the account that owns it) deletes the group's entity, and the cascade took
-- every report on the group with it. Reports now keep a copy of their target
-- taken when filed: its type, its name and the users behind it (the members
-- of a group), so a moderator can still read and act on them.
ALTER TABLE user_reports DROP CONSTRAINT user_reports_reported_entity_id_fkey;
ALTER TABLE user_reports
    ADD COLUMN target_type VARCHAR(20) NOT NULL DEFAULT '',
    ADD COLUMN target_name TEXT NOT NULL DEFAULT '',
    ADD COLUMN target_user_ids JSONB NOT NULL DEFAULT '[]';

UPDATE user_reports r SET
    target_type = e.type,
    target_name = COALESCE(u.full_name, g.name, ''),
    target_user_ids = COALESCE((SELECT jsonb_agg(x.user_id) FROM entity_user_ids(r.reported_entity_id) x), '[]')
FROM entities e
LEFT JOIN users u ON u.entity_id = e.id
LEFT JOIN groups g ON g.entity_id = e.id
WHERE e.id = r.reported_entity_id;

-- "Reports about this user" also finds reports on groups they were in.
CREATE INDEX idx_user_reports_target_user_ids ON user_reports USING GIN (target_user_ids jsonb_path_ops);
