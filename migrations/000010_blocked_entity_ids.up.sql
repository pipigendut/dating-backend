-- entities_blocked(p, q) used to scan the whole user_blocks table on every
-- call (its OR of IN-subqueries cannot use an index), and discovery called it
-- once per candidate: about 40 ms a call with 400k blocks, hours for a feed.
--
-- blocked_entity_ids(p) returns, in one pass of index lookups, every entity
-- that p must not see. Queries exclude that set once instead of testing each
-- row, and entities_blocked becomes a lookup in it. The rule is unchanged:
-- q is in the set exactly when someone behind p blocked q or a user behind q,
-- or someone behind q blocked p or a user behind p. Blocking a user therefore
-- also hides every group that user is in, both ways.
--
-- The functions only read, so they are marked PARALLEL SAFE: a function
-- without that marking keeps the whole discovery query off parallel workers.
ALTER FUNCTION entity_user_ids(UUID) PARALLEL SAFE;

CREATE FUNCTION blocked_entity_ids(p UUID) RETURNS TABLE (entity_id UUID)
LANGUAGE sql STABLE PARALLEL SAFE AS $$
    WITH mine AS (
        -- The users behind p.
        SELECT user_id FROM entity_user_ids(p)
    ), my_entities AS (
        -- p, and the own entity of each user behind it.
        SELECT p AS id
        UNION
        SELECT u.entity_id FROM users u JOIN mine ON u.id = mine.user_id
    ), blocked_by_us AS (
        SELECT b.blocked_entity_id AS id
        FROM user_blocks b JOIN mine ON b.blocker_user_id = mine.user_id
    ), hidden_users AS (
        -- Users we blocked, and users who blocked us.
        SELECT u.id FROM users u JOIN blocked_by_us bu ON u.entity_id = bu.id
        UNION
        SELECT b.blocker_user_id FROM user_blocks b JOIN my_entities me ON b.blocked_entity_id = me.id
    )
    SELECT id FROM blocked_by_us
    UNION
    SELECT u.entity_id FROM users u JOIN hidden_users h ON u.id = h.id
    UNION
    SELECT g.entity_id
    FROM group_members gm JOIN groups g ON g.id = gm.group_id JOIN hidden_users h ON gm.user_id = h.id
$$;

CREATE OR REPLACE FUNCTION entities_blocked(p UUID, q UUID) RETURNS BOOLEAN
LANGUAGE sql STABLE PARALLEL SAFE AS $$
    SELECT EXISTS (SELECT 1 FROM blocked_entity_ids(p) b WHERE b.entity_id = q)
$$;
