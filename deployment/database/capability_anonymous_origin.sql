DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'cap_invocations'::regclass
          AND conname = 'cap_invocations_origin_check'
          AND strpos(pg_get_constraintdef(oid), '''anonymous''') = 0
    ) THEN
        ALTER TABLE cap_invocations
            DROP CONSTRAINT cap_invocations_origin_check,
            ADD CONSTRAINT cap_invocations_origin_check
            CHECK (origin IN ('human-ui', 'agent', 'workflow', 'api', 'event', 'approval', 'capability', 'automation', 'anonymous'));
    END IF;
END
$$;
