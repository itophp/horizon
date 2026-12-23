CREATE TABLE IF NOT EXISTS approval_previews (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL,
    draft_id TEXT NOT NULL,
    revision BIGINT NOT NULL,
    department_id BIGINT NOT NULL,
    digest TEXT NOT NULL,
    preview JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id,id),
    FOREIGN KEY (tenant_id,draft_id) REFERENCES approval_drafts (tenant_id,id),
    FOREIGN KEY (tenant_id,department_id) REFERENCES identity_departments (tenant_id,id)
);
CREATE INDEX IF NOT EXISTS approval_preview_draft_idx ON approval_previews (tenant_id,draft_id,revision);
CREATE INDEX IF NOT EXISTS approval_active_publication_idx ON approval_publications (tenant_id,version_id)
    WHERE result->>'status'='active';
