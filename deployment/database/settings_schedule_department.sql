-- Scheduling uses the authenticated tenant account and optional binding.
-- Keep existing department references and their tenant-scoped foreign key.
ALTER TABLE gov_settings_schedules ALTER COLUMN department_id DROP NOT NULL;
