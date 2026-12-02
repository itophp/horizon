-- Workspace senders have no department. Preserve the foreign key for existing
-- announcements sent in a department context.
ALTER TABLE gov_announcements ALTER COLUMN department_id DROP NOT NULL;
