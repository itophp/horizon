-- Account-owned files also support workspace members without a department.
-- Existing department assignments remain checked by the composite foreign key.
ALTER TABLE gov_files ALTER COLUMN department_id DROP NOT NULL;
