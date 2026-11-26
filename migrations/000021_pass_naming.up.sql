UPDATE swipes SET direction = 'PASS' WHERE direction = 'DISLIKE';

UPDATE app_configs SET key = 'pass_recycle_minutes', updated_at = now()
WHERE key = 'dislike_recycle_minutes'
  AND NOT EXISTS (SELECT 1 FROM app_configs WHERE key = 'pass_recycle_minutes');
DELETE FROM app_configs WHERE key = 'dislike_recycle_minutes';
