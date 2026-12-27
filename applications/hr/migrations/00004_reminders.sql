-- Supplement a missing date without overwriting the original approved dossier.
ALTER TABLE hr_employees ADD COLUMN IF NOT EXISTS id_expiry date;

-- Claim each daily channel before sending. An interrupted or uncertain send
-- stays reserved so that replay cannot send a second external message.
CREATE TABLE IF NOT EXISTS hr_reminder_deliveries (
    id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
    tenant_id text NOT NULL,
    recipient_id bigint NOT NULL,
    actor_id bigint NOT NULL,
    service_day date NOT NULL,
    channel text NOT NULL CHECK (channel IN ('inbox','wecom')),
    state text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id,recipient_id) REFERENCES iam_accounts(tenant_id,id),
    FOREIGN KEY (tenant_id,actor_id) REFERENCES iam_accounts(tenant_id,id),
    UNIQUE (tenant_id,service_day,recipient_id,channel)
);

ALTER TABLE hr_reminder_deliveries ADD COLUMN IF NOT EXISTS invocation_id text;
ALTER TABLE hr_reminder_deliveries DROP CONSTRAINT IF EXISTS hr_reminder_deliveries_state_check;
ALTER TABLE hr_reminder_deliveries ADD CONSTRAINT hr_reminder_deliveries_state_check
    CHECK (state IN ('sending','awaiting','submitted','failed','unknown'));
