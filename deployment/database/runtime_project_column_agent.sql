-- Provision new workspaces with the Agent-enabled project list.
-- Installed versions and tenant definitions advance only through Runtime upgrade.
UPDATE runtime_installation_templates
SET version = '2.0.8'
WHERE plugin_id = 'com.horizon.projects' AND version = '2.0.7';
