-- A message can be deleted (purged after its retention) while another
-- message still replies to it; the reply then just loses the reference.
ALTER TABLE messages DROP CONSTRAINT messages_reply_to_id_fkey;
ALTER TABLE messages ADD CONSTRAINT messages_reply_to_id_fkey
    FOREIGN KEY (reply_to_id) REFERENCES messages(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_messages_deleted_at_purge ON messages (deleted_at) WHERE deleted_at IS NOT NULL;
