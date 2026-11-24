-- A user blocks an entity: another user, or a group (double date). Blocking
-- is mutual in effect: neither side sees the other in discovery, likes or
-- profiles, and a chat between them is locked.
CREATE TABLE user_blocks (
    id UUID PRIMARY KEY,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    blocker_user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    blocked_entity_id UUID NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    CONSTRAINT uq_user_blocks UNIQUE (blocker_user_id, blocked_entity_id)
);
CREATE INDEX idx_user_blocks_blocked_entity_id ON user_blocks(blocked_entity_id);

-- The users behind an entity: the user itself, or the members of a group.
CREATE FUNCTION entity_user_ids(eid UUID) RETURNS TABLE (user_id UUID)
LANGUAGE sql STABLE AS $$
    SELECT u.id FROM users u WHERE u.entity_id = eid
    UNION
    SELECT gm.user_id FROM groups g JOIN group_members gm ON gm.group_id = g.id WHERE g.entity_id = eid
$$;

-- Whether entities p and q must not see each other: someone behind one of
-- them blocked the other entity, or blocked one of the users behind it. So
-- blocking a user also hides every group that user is in, both ways.
CREATE FUNCTION entities_blocked(p UUID, q UUID) RETURNS BOOLEAN
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1
        FROM user_blocks b
        WHERE (
            b.blocker_user_id IN (SELECT user_id FROM entity_user_ids(p))
            AND (b.blocked_entity_id = q
                 OR b.blocked_entity_id IN (SELECT u.entity_id FROM users u WHERE u.id IN (SELECT user_id FROM entity_user_ids(q))))
        ) OR (
            b.blocker_user_id IN (SELECT user_id FROM entity_user_ids(q))
            AND (b.blocked_entity_id = p
                 OR b.blocked_entity_id IN (SELECT u.entity_id FROM users u WHERE u.id IN (SELECT user_id FROM entity_user_ids(p))))
        )
    )
$$;
