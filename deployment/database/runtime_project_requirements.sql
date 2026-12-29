-- Only advance the default for new installations. Existing tenants keep their published snapshot.
UPDATE runtime_installation_templates
SET version = '2.0.11'
WHERE plugin_id = 'com.horizon.projects' AND version IN ('2.0.8', '2.0.9', '2.0.10');
