-- "Undo swipe" is now "Rewind" (a dislike only).
UPDATE subscription_plan_features
SET feature_key = 'rewind', display_title = 'Rewind', updated_at = now()
WHERE feature_key = 'undo_swipe';
