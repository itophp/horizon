UPDATE runtime_installation_templates
SET version = '1.1.1'
WHERE plugin_id = 'builtin:capabilities' AND version = '1.1.0';
