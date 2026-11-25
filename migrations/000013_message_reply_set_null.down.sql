DROP INDEX IF EXISTS idx_messages_deleted_at_purge;
ALTER TABLE messages DROP CONSTRAINT messages_reply_to_id_fkey;
ALTER TABLE messages ADD CONSTRAINT messages_reply_to_id_fkey
    FOREIGN KEY (reply_to_id) REFERENCES messages(id);
