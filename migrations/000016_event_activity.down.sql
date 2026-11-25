ALTER TABLE user_reports DROP COLUMN IF EXISTS event_comment_id, DROP COLUMN IF EXISTS event_id;
DROP TABLE IF EXISTS event_results;
DROP TABLE IF EXISTS event_comments;
-- Event chats cannot exist without their columns.
DELETE FROM conversations WHERE type = 'event';
ALTER TABLE conversations DROP COLUMN IF EXISTS event_match_id, DROP COLUMN IF EXISTS event_id;
DROP TABLE IF EXISTS event_matches;
DROP TABLE IF EXISTS event_likes;
