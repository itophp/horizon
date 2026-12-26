-- Existing tasks and briefs have no historical assignment evidence. Revision
-- zero marks that baseline. Never infer an event or replay from that value.
ALTER TABLE project_tasks ADD COLUMN IF NOT EXISTS assignment_revision bigint NOT NULL DEFAULT 0 CHECK (assignment_revision>=0);
ALTER TABLE project_task_briefs ADD COLUMN IF NOT EXISTS assignment_revision bigint NOT NULL DEFAULT 0 CHECK (assignment_revision>=0);
