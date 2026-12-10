-- Use the Workflow-backed project form when provisioning a new workspace.
-- Existing project installations adopt the version through Runtime upgrade.
UPDATE runtime_installation_templates
SET version = '2.0.7'
WHERE plugin_id = 'com.horizon.projects' AND version = '2.0.4';
