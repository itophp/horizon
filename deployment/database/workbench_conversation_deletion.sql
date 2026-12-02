ALTER TABLE ai_conversations ADD COLUMN IF NOT EXISTS deleted_at timestamptz;
