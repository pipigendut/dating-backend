UPDATE swipes SET direction = 'DISLIKE' WHERE direction = 'PASS';

UPDATE app_configs SET key = 'dislike_recycle_minutes', updated_at = now()
WHERE key = 'pass_recycle_minutes'
  AND NOT EXISTS (SELECT 1 FROM app_configs WHERE key = 'dislike_recycle_minutes');
DELETE FROM app_configs WHERE key = 'pass_recycle_minutes';
