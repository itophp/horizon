CREATE TABLE IF NOT EXISTS approval_upload_fields (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id TEXT NOT NULL,
    file_id BIGINT NOT NULL,
    version_id BIGINT NOT NULL,
    field_key TEXT NOT NULL,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, file_id),
    FOREIGN KEY (tenant_id, file_id) REFERENCES gov_files (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, version_id) REFERENCES approval_template_versions (tenant_id, id)
);
