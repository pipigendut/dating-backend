UPDATE app_configs
SET value = '"auto"'::jsonb, updated_at = NOW()
WHERE key = 'face_verification_mode' AND value IN ('"auto_onnx"'::jsonb, '"auto_mock"'::jsonb);
