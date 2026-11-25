-- Unmatching used to delete the chat at once, so someone could unmatch to
-- erase what they wrote before the other person reported them. Now an
-- ended chat is hidden (deleted_at) and its participants removed, so nobody
-- can open it, but its messages are kept for 30 days as report evidence;
-- the app purges them after that.
--
-- ended_entity1_id / ended_entity2_id record the two sides of the match,
-- since the match itself is deleted.
ALTER TABLE conversations
    ADD COLUMN ended_entity1_id UUID,
    ADD COLUMN ended_entity2_id UUID;
CREATE INDEX idx_conversations_ended_entity1 ON conversations (ended_entity1_id) WHERE ended_entity1_id IS NOT NULL;
CREATE INDEX idx_conversations_ended_entity2 ON conversations (ended_entity2_id) WHERE ended_entity2_id IS NOT NULL;

-- A conversation outlives its match now. This also fixes disbanding a group
-- that had matches: its soft-deleted chats still referenced the matches, so
-- deleting them failed.
ALTER TABLE conversations DROP CONSTRAINT conversations_entity_id_fkey;
ALTER TABLE conversations ADD CONSTRAINT conversations_entity_id_fkey
    FOREIGN KEY (entity_id) REFERENCES matches(id) ON DELETE SET NULL;

-- Purging a chat removes its read receipts too.
ALTER TABLE message_reads DROP CONSTRAINT message_reads_conversation_id_fkey;
ALTER TABLE message_reads ADD CONSTRAINT message_reads_conversation_id_fkey
    FOREIGN KEY (conversation_id) REFERENCES conversations(id) ON DELETE CASCADE;
