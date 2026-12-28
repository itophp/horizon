-- Future tenants use the managed Runtime versions that declare capability permissions.
UPDATE runtime_installation_templates AS template
SET version = release.version
FROM (VALUES
    ('system.identity', '2.3.5', ARRAY['2.3.0', '2.3.1', '2.3.2', '2.3.3', '2.3.4']),
    ('builtin:system-settings', '1.0.8', ARRAY['1.0.3', '1.0.6', '1.0.7']),
    ('builtin:automation', '1.0.3', ARRAY['1.0.1', '1.0.2']),
    ('builtin:mail', '1.1.19', ARRAY['1.0.0', '1.1.11', '1.1.12', '1.1.13', '1.1.14', '1.1.15', '1.1.16', '1.1.17', '1.1.18'])
) AS release(plugin_id, version, prior_versions)
WHERE template.plugin_id = release.plugin_id AND template.version = ANY(release.prior_versions);
