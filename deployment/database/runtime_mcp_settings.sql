INSERT INTO runtime_installation_templates (plugin_id, version, application_id, enabled)
VALUES ('builtin:ai-settings', '1.0.5', 'ai-settings', true)
ON CONFLICT (plugin_id) DO UPDATE SET version = EXCLUDED.version
WHERE runtime_installation_templates.version IN ('1.0.0', '1.0.1', '1.0.2', '1.0.3', '1.0.4');

UPDATE runtime_installation_templates
SET version = '1.0.5'
WHERE plugin_id = 'builtin:agent-collaboration' AND version IN ('1.0.3', '1.0.4');
