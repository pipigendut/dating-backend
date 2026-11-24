-- Restore the per-pair definition from 000008.
CREATE OR REPLACE FUNCTION entities_blocked(p UUID, q UUID) RETURNS BOOLEAN
LANGUAGE sql STABLE PARALLEL UNSAFE AS $$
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

DROP FUNCTION IF EXISTS blocked_entity_ids(UUID);
ALTER FUNCTION entity_user_ids(UUID) PARALLEL UNSAFE;
