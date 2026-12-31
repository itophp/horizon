CREATE TABLE IF NOT EXISTS hr_temporary_workers (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    owner_id bigint NOT NULL,
    employee_no text NOT NULL CHECK (btrim(employee_no) <> ''),
    department_id bigint,
    job_id bigint,
    profile jsonb NOT NULL,
    start_date date NOT NULL,
    end_date date CHECK (end_date >= start_date),
    revision bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id,organization_id) REFERENCES identity_organizations(tenant_id,id),
    FOREIGN KEY (tenant_id,owner_id) REFERENCES iam_accounts(tenant_id,id),
    FOREIGN KEY (tenant_id,department_id) REFERENCES identity_departments(tenant_id,id),
    FOREIGN KEY (tenant_id,organization_id,job_id) REFERENCES hr_catalog_entries(tenant_id,organization_id,id)
);
CREATE INDEX IF NOT EXISTS hr_temporary_scope ON hr_temporary_workers(tenant_id,organization_id,owner_id,id);
CREATE UNIQUE INDEX IF NOT EXISTS hr_temporary_number ON hr_temporary_workers(tenant_id,lower(employee_no));

-- One serialisation point for both registers. AFTER INSERT also covers direct
-- imports, without reserving numbers for rows skipped by ON CONFLICT.
CREATE TABLE IF NOT EXISTS hr_person_numbers (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    employee_no text NOT NULL,
    temporary boolean NOT NULL,
    person_id bigint NOT NULL,
    UNIQUE (tenant_id,temporary,person_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS hr_person_number ON hr_person_numbers(tenant_id,lower(employee_no));

CREATE OR REPLACE FUNCTION hr_register_person_number() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO hr_person_numbers(tenant_id,employee_no,temporary,person_id)
    VALUES(NEW.tenant_id,NEW.employee_no,TG_TABLE_NAME='hr_temporary_workers',NEW.id)
    ON CONFLICT (tenant_id,temporary,person_id) DO UPDATE SET employee_no=excluded.employee_no;
    RETURN NEW;
END;
$$;

CREATE OR REPLACE TRIGGER hr_register_employee
    AFTER INSERT OR UPDATE OF employee_no ON hr_employees
    FOR EACH ROW EXECUTE FUNCTION hr_register_person_number();
CREATE OR REPLACE TRIGGER hr_register_temporary
    AFTER INSERT OR UPDATE OF employee_no ON hr_temporary_workers
    FOR EACH ROW EXECUTE FUNCTION hr_register_person_number();

INSERT INTO hr_person_numbers(tenant_id,employee_no,temporary,person_id)
SELECT e.tenant_id,e.employee_no,false,e.id FROM hr_employees e
WHERE NOT EXISTS (SELECT 1 FROM hr_person_numbers n WHERE n.tenant_id=e.tenant_id AND NOT n.temporary AND n.person_id=e.id);
