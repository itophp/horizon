-- NULL inherits the deployment's policy. Explicit choices survive restarts.
ALTER TABLE runtime_installations
    ADD COLUMN IF NOT EXISTS version_policy text CHECK (version_policy IN ('latest', 'fixed'));
