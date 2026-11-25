-- Events: isolated spaces an admin creates, run by organizers (users the
-- admin picks), with participants the organizers invite. starts_at/ends_at
-- are informational: an organizer (or an admin) moves the status by hand.
CREATE TABLE events (
    id UUID PRIMARY KEY,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    title VARCHAR(120) NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    location TEXT NOT NULL DEFAULT '',
    cover_media_id UUID REFERENCES media(id) ON DELETE SET NULL,
    starts_at TIMESTAMP WITH TIME ZONE NOT NULL,
    ends_at TIMESTAMP WITH TIME ZONE NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'draft'
        CHECK (status IN ('draft', 'published', 'ongoing', 'ended', 'cancelled')),
    quota INTEGER NOT NULL CHECK (quota > 0),
    max_quota INTEGER NOT NULL,
    primary_color CHAR(7) NOT NULL CHECK (primary_color ~ '^#[0-9A-F]{6}$'),
    secondary_color CHAR(7) NOT NULL CHECK (secondary_color ~ '^#[0-9A-F]{6}$'),
    -- Who takes part: users for now; groups (double dates) may come later.
    participant_kind VARCHAR(20) NOT NULL DEFAULT 'user' CHECK (participant_kind IN ('user')),
    -- Room for options added later without a schema change.
    settings JSONB NOT NULL DEFAULT '{}',
    created_by_admin_id UUID REFERENCES admins(id) ON DELETE SET NULL,
    published_at TIMESTAMP WITH TIME ZONE,
    started_at TIMESTAMP WITH TIME ZONE,
    ended_at TIMESTAMP WITH TIME ZONE,
    cancelled_at TIMESTAMP WITH TIME ZONE,
    CONSTRAINT chk_events_times CHECK (ends_at > starts_at),
    CONSTRAINT chk_events_quota CHECK (max_quota >= quota)
);
CREATE INDEX idx_events_status_starts ON events (status, starts_at);

-- Organizers run an event; they are not participants.
CREATE TABLE event_organizers (
    event_id UUID NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    added_by_admin_id UUID REFERENCES admins(id) ON DELETE SET NULL,
    PRIMARY KEY (event_id, user_id)
);
CREATE INDEX idx_event_organizers_user ON event_organizers (user_id);

-- Invitations, by organizers: to an account (direct), or a single-use link
-- (only the token's hash is stored).
CREATE TABLE event_invites (
    id UUID PRIMARY KEY,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    event_id UUID NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    inviter_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    kind VARCHAR(10) NOT NULL CHECK (kind IN ('direct', 'link')),
    invitee_user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    token_hash CHAR(64) UNIQUE,
    status VARCHAR(20) NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'accepted', 'declined', 'revoked')),
    expires_at TIMESTAMP WITH TIME ZONE NOT NULL,
    responded_at TIMESTAMP WITH TIME ZONE,
    used_by_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    CONSTRAINT chk_event_invites_kind CHECK (
        (kind = 'direct' AND invitee_user_id IS NOT NULL AND token_hash IS NULL) OR
        (kind = 'link' AND invitee_user_id IS NULL AND token_hash IS NOT NULL))
);
CREATE INDEX idx_event_invites_event ON event_invites (event_id, created_at DESC);
CREATE INDEX idx_event_invites_invitee ON event_invites (invitee_user_id) WHERE status = 'pending';
-- One pending direct invite per person and event.
CREATE UNIQUE INDEX uq_event_invites_pending_direct ON event_invites (event_id, invitee_user_id)
    WHERE kind = 'direct' AND status = 'pending';

-- Participants, by entity (a user now; a group later). A removed participant
-- keeps the row (removed_at) and can be invited again.
CREATE TABLE event_participants (
    id UUID PRIMARY KEY,
    event_id UUID NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    entity_id UUID NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    joined_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    invite_id UUID REFERENCES event_invites(id) ON DELETE SET NULL,
    removed_at TIMESTAMP WITH TIME ZONE,
    removed_by_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    removed_by_admin_id UUID REFERENCES admins(id) ON DELETE SET NULL,
    CONSTRAINT uq_event_participants UNIQUE (event_id, entity_id)
);
CREATE INDEX idx_event_participants_entity ON event_participants (entity_id);

-- Event cover images are uploaded from the dashboard.
INSERT INTO role_permissions (id, created_at, updated_at, role_id, permission)
SELECT gen_random_uuid(), NOW(), NOW(), rp.role_id, p.permission
FROM role_permissions rp
CROSS JOIN (VALUES ('events.view'), ('events.manage')) AS p(permission)
WHERE rp.permission = 'ads.manage'
ON CONFLICT (role_id, permission) DO NOTHING;
