-- Workspace administrators need no department to schedule a publication.
-- The tenant-scoped foreign key still checks every supplied department.
ALTER TABLE gov_settings_schedules ALTER COLUMN department_id DROP NOT NULL;
