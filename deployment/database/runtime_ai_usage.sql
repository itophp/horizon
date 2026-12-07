INSERT INTO runtime_installation_templates (plugin_id, version, application_id, enabled)
VALUES ('builtin:ai-usage', '1.0.1', 'ai-usage', true)
ON CONFLICT (plugin_id) DO UPDATE
SET version = EXCLUDED.version
WHERE runtime_installation_templates.version = '1.0.0';
