CREATE TABLE IF NOT EXISTS approval_templates (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id TEXT NOT NULL,
    owner_id BIGINT NOT NULL,
    template_code TEXT NOT NULL,
    title TEXT NOT NULL,
    revision BIGINT NOT NULL,
    design JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, template_code),
    FOREIGN KEY (tenant_id, owner_id) REFERENCES iam_accounts (tenant_id, id)
);

CREATE TABLE IF NOT EXISTS approval_template_versions (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id TEXT NOT NULL,
    template_id BIGINT NOT NULL,
    version BIGINT NOT NULL,
    design JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, template_id, version),
    FOREIGN KEY (tenant_id, template_id) REFERENCES approval_templates (tenant_id, id)
);

CREATE TABLE IF NOT EXISTS approval_publications (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id TEXT NOT NULL,
    version_id BIGINT NOT NULL,
    connection_key TEXT NOT NULL,
    config_revision BIGINT NOT NULL,
    request_id TEXT NOT NULL,
    result JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, connection_key, request_id),
    FOREIGN KEY (tenant_id, version_id) REFERENCES approval_template_versions (tenant_id, id)
);

CREATE TABLE IF NOT EXISTS approval_drafts (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL,
    owner_id BIGINT NOT NULL,
    version_id BIGINT NOT NULL,
    revision BIGINT NOT NULL,
    form_values JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, owner_id) REFERENCES iam_accounts (tenant_id, id),
    FOREIGN KEY (tenant_id, version_id) REFERENCES approval_template_versions (tenant_id, id)
);

CREATE TABLE IF NOT EXISTS approval_instances (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL,
    applicant_id BIGINT NOT NULL,
    version_id BIGINT NOT NULL,
    connection_key TEXT NOT NULL,
    external_no TEXT,
    snapshot JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, connection_key, external_no),
    FOREIGN KEY (tenant_id, applicant_id) REFERENCES iam_accounts (tenant_id, id),
    FOREIGN KEY (tenant_id, version_id) REFERENCES approval_template_versions (tenant_id, id)
);

CREATE TABLE IF NOT EXISTS approval_submissions (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id TEXT NOT NULL,
    instance_id TEXT NOT NULL,
    request_id TEXT NOT NULL,
    receipt JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, request_id),
    FOREIGN KEY (tenant_id, instance_id) REFERENCES approval_instances (tenant_id, id)
);

CREATE TABLE IF NOT EXISTS approval_attachments (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id TEXT NOT NULL,
    instance_id TEXT NOT NULL,
    source_ref TEXT NOT NULL,
    file_id BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, instance_id) REFERENCES approval_instances (tenant_id, id),
    FOREIGN KEY (tenant_id, file_id) REFERENCES gov_files (tenant_id, id)
);

CREATE TABLE IF NOT EXISTS approval_inbox (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id TEXT NOT NULL,
    connection_key TEXT NOT NULL,
    event_key TEXT NOT NULL,
    payload JSONB NOT NULL,
    processed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, connection_key, event_key)
);

CREATE INDEX IF NOT EXISTS approval_template_owner_idx ON approval_templates (tenant_id, owner_id, id DESC);
CREATE INDEX IF NOT EXISTS approval_inbox_pending_idx ON approval_inbox (tenant_id, id) WHERE processed_at IS NULL;
