ALTER TABLE message_reads DROP CONSTRAINT message_reads_conversation_id_fkey;
ALTER TABLE message_reads ADD CONSTRAINT message_reads_conversation_id_fkey
    FOREIGN KEY (conversation_id) REFERENCES conversations(id);

-- Conversations whose match is gone cannot point back to it.
UPDATE conversations SET entity_id = NULL WHERE entity_id IS NOT NULL AND entity_id NOT IN (SELECT id FROM matches);
ALTER TABLE conversations DROP CONSTRAINT conversations_entity_id_fkey;
ALTER TABLE conversations ADD CONSTRAINT conversations_entity_id_fkey
    FOREIGN KEY (entity_id) REFERENCES matches(id);

DROP INDEX IF EXISTS idx_conversations_ended_entity2;
DROP INDEX IF EXISTS idx_conversations_ended_entity1;
ALTER TABLE conversations DROP COLUMN IF EXISTS ended_entity2_id, DROP COLUMN IF EXISTS ended_entity1_id;
