-- A user reports another user or a group (double date) to the moderators.
-- Admins review open reports in the dashboard and either dismiss them or act
-- on them (ban). A report made from a chat keeps a copy of the last messages
-- as evidence, so deleting them later does not erase it.
CREATE TABLE user_reports (
    id UUID PRIMARY KEY,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    reporter_user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    reported_entity_id UUID NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    reason VARCHAR(40) NOT NULL CHECK (reason IN (
        'fake_profile', 'inappropriate_content', 'harassment', 'scam', 'underage', 'other'
    )),
    details TEXT NOT NULL DEFAULT '',
    conversation_id UUID REFERENCES conversations(id) ON DELETE SET NULL,
    evidence JSONB,
    status VARCHAR(20) NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'dismissed', 'actioned')),
    resolved_at TIMESTAMP WITH TIME ZONE,
    resolved_by_admin_id UUID REFERENCES admins(id) ON DELETE SET NULL,
    resolution_note TEXT NOT NULL DEFAULT '',
    -- The user who was banned when the report was acted on (for a group, the
    -- member the moderator chose).
    action_user_id UUID REFERENCES users(id) ON DELETE SET NULL
);

-- One open report per reporter and target: reporting again while the first is
-- still open adds nothing.
CREATE UNIQUE INDEX uq_user_reports_open ON user_reports (reporter_user_id, reported_entity_id) WHERE status = 'open';
CREATE INDEX idx_user_reports_status_created ON user_reports (status, created_at DESC);
CREATE INDEX idx_user_reports_reported_entity ON user_reports (reported_entity_id);

-- Whoever can ban users can also handle reports.
INSERT INTO role_permissions (id, created_at, updated_at, role_id, permission)
SELECT gen_random_uuid(), NOW(), NOW(), rp.role_id, p.permission
FROM role_permissions rp
CROSS JOIN (VALUES ('reports.view'), ('reports.manage')) AS p(permission)
WHERE rp.permission = 'users.manage'
ON CONFLICT (role_id, permission) DO NOTHING;
