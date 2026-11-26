-- A swipe to the left is a "pass" everywhere: the stored direction and its
-- config. (Candidate filtering already looked for 'PASS', so passed profiles
-- were not kept out for pass_recycle_minutes until now.)
UPDATE swipes SET direction = 'PASS' WHERE direction = 'DISLIKE';

UPDATE app_configs SET key = 'pass_recycle_minutes', updated_at = now()
WHERE key = 'dislike_recycle_minutes'
  AND NOT EXISTS (SELECT 1 FROM app_configs WHERE key = 'pass_recycle_minutes');
DELETE FROM app_configs WHERE key = 'dislike_recycle_minutes';
