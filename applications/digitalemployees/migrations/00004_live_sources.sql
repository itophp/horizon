-- The former version could only create synthetic roles and observations.
-- Delete dependent rows first. A repeated plugin start must never remove a live post.
DO $upgrade$
BEGIN
    IF EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema()
               AND table_name='digital_employee_runs' AND column_name='sample') THEN
        DELETE FROM digital_employee_tasks;
        DELETE FROM digital_employee_receipts;
        DELETE FROM digital_employee_approvals;
        DELETE FROM digital_employee_records;
        DELETE FROM digital_employee_items;
        DELETE FROM digital_employee_duties;
        DELETE FROM digital_employees;

        DELETE FROM digital_employee_drafts d USING digital_employee_runs r
         WHERE (d.tenant_id,d.run_id)=(r.tenant_id,r.id) AND NOT (r.config ? 'allow');
        DELETE FROM digital_employee_runs WHERE NOT (config ? 'allow');
        DELETE FROM digital_employee_posts WHERE NOT (config ? 'allow');
    END IF;
END
$upgrade$;

ALTER TABLE digital_employee_posts ADD COLUMN IF NOT EXISTS enabled_at timestamptz;
ALTER TABLE digital_employee_posts ADD COLUMN IF NOT EXISTS next_poll_at timestamptz;
ALTER TABLE digital_employee_runs DROP COLUMN IF EXISTS sample;
ALTER TABLE digital_employee_runs ADD COLUMN IF NOT EXISTS observation_digest text NOT NULL DEFAULT '';
ALTER TABLE digital_employee_runs ADD COLUMN IF NOT EXISTS trigger_depth integer NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS digital_employee_due_posts ON digital_employee_posts(next_poll_at,id)
    WHERE enabled AND next_poll_at IS NOT NULL;
