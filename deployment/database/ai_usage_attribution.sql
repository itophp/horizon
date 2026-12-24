ALTER TABLE ai_model_usage ADD COLUMN IF NOT EXISTS agent_source text NOT NULL DEFAULT '';
ALTER TABLE ai_model_usage ADD COLUMN IF NOT EXISTS purpose text NOT NULL DEFAULT '';
