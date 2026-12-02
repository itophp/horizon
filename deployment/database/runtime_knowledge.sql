INSERT INTO runtime_installation_templates (plugin_id, version, application_id, enabled)
VALUES ('builtin:knowledge', '1.0.1', 'knowledge', true)
ON CONFLICT (plugin_id) DO NOTHING;
