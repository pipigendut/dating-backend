-- What participants do in an event: like each other (a mutual like is a
-- match with a chat scoped to the event), comment on each other's profile
-- (one reply level), and, when the event ends, a frozen ranking by likes.

CREATE TABLE event_likes (
    event_id UUID NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    liker_entity_id UUID NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    liked_entity_id UUID NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    PRIMARY KEY (event_id, liker_entity_id, liked_entity_id),
    CONSTRAINT chk_event_likes_not_self CHECK (liker_entity_id <> liked_entity_id)
);
CREATE INDEX idx_event_likes_liked ON event_likes (event_id, liked_entity_id);

-- A mutual like. entity1_id < entity2_id, so a pair has one row.
CREATE TABLE event_matches (
    id UUID PRIMARY KEY,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    event_id UUID NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    entity1_id UUID NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    entity2_id UUID NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    CONSTRAINT chk_event_matches_order CHECK (entity1_id < entity2_id),
    CONSTRAINT uq_event_matches UNIQUE (event_id, entity1_id, entity2_id)
);

-- An event match's chat is a conversation of type 'event'. It stays out of
-- the app's own chat lists and is read-only once the event is over.
ALTER TABLE conversations
    ADD COLUMN event_id UUID REFERENCES events(id) ON DELETE CASCADE,
    ADD COLUMN event_match_id UUID REFERENCES event_matches(id) ON DELETE SET NULL;
CREATE INDEX idx_conversations_event_match ON conversations (event_match_id) WHERE event_match_id IS NOT NULL;

CREATE TABLE event_comments (
    id UUID PRIMARY KEY,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    event_id UUID NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    -- The participant whose profile the comment is on.
    target_entity_id UUID NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    author_user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    -- Set on a reply; always a top-level comment (one level only).
    parent_id UUID REFERENCES event_comments(id) ON DELETE CASCADE,
    body TEXT NOT NULL CHECK (char_length(body) BETWEEN 1 AND 1000),
    deleted_at TIMESTAMP WITH TIME ZONE,
    deleted_by_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    deleted_by_admin_id UUID REFERENCES admins(id) ON DELETE SET NULL
);
CREATE INDEX idx_event_comments_target ON event_comments (event_id, target_entity_id, created_at);
CREATE INDEX idx_event_comments_parent ON event_comments (parent_id) WHERE parent_id IS NOT NULL;

-- The ranking, frozen when the event ends.
CREATE TABLE event_results (
    event_id UUID NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    entity_id UUID NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    likes INTEGER NOT NULL,
    rank INTEGER NOT NULL,
    -- When they reached their final count: breaks ties (earlier ranks higher).
    reached_at TIMESTAMP WITH TIME ZONE NOT NULL,
    PRIMARY KEY (event_id, entity_id)
);
CREATE INDEX idx_event_results_rank ON event_results (event_id, rank);

-- Reports can come from inside an event (a profile, a comment, a chat).
ALTER TABLE user_reports
    ADD COLUMN event_id UUID REFERENCES events(id) ON DELETE SET NULL,
    ADD COLUMN event_comment_id UUID REFERENCES event_comments(id) ON DELETE SET NULL;
