-- Only an explicitly issued draft can be completed from a mobile link.
ALTER TABLE hr_onboardings
    ADD COLUMN IF NOT EXISTS supplement_token_hash text,
    ADD COLUMN IF NOT EXISTS supplement_expires_at timestamptz;

CREATE UNIQUE INDEX IF NOT EXISTS hr_onboarding_supplement_token
    ON hr_onboardings(tenant_id, supplement_token_hash)
    WHERE supplement_token_hash IS NOT NULL;
