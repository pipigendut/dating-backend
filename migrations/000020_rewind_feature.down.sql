UPDATE subscription_plan_features
SET feature_key = 'undo_swipe', display_title = 'Undo swipe', updated_at = now()
WHERE feature_key = 'rewind';
