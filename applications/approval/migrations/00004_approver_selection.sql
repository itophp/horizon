-- Selection depends on the initiating department and is independent of form controls.
ALTER TABLE approval_drafts ADD COLUMN IF NOT EXISTS approver_selection JSONB;
