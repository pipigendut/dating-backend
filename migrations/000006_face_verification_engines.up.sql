-- face_verification_mode now names the engine: auto_onnx | auto_mock | manual.
-- The old "auto" used the engine from the FACE_VERIFICATION_PROVIDER env var,
-- which is no longer read; it becomes auto_onnx, the production engine.
UPDATE app_configs
SET value = '"auto_onnx"'::jsonb, updated_at = NOW()
WHERE key = 'face_verification_mode' AND value = '"auto"'::jsonb;
